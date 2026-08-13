package server

import (
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"canyon/protocol"
)

// one listen socket from one db
type Server struct {
	config Config
	db     *DB
	conns  atomic.Int64
}

func New(config Config, db *DB) *Server {
	return &Server{config: config, db: db}
}

func (s *Server) Listen() error {
	if !s.config.Conn.Enabled {
		return errors.New("no protocols enabled")
	}

	listener, err := s.listener()
	if err != nil {
		return err
	}
	defer listener.Close()

	slog.Info("listening for connections", "address", listener.Addr())
	return s.Serve(listener)
}

func (s *Server) Serve(listener net.Listener) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		go s.serve(conn)
	}
}

func (s *Server) listener() (net.Listener, error) {
	if !s.config.Conn.TLS {
		return net.Listen("tcp", s.config.Address())
	}

	cert, err := tls.LoadX509KeyPair(s.config.TLS.Cert, s.config.TLS.Key)
	if err != nil {
		return nil, err
	}
	config := &tls.Config{Certificates: []tls.Certificate{cert}}
	return tls.Listen("tcp", s.config.Address(), config)
}

// run one connection to completion.
func (s *Server) serve(stream net.Conn) {
	conn := protocol.NewConn(stream, s.config.MaxMessageSize)
	defer conn.Close()

	if s.conns.Load() >= int64(s.config.MaxConns) {
		// hmm
		slog.Warn("too many connections", "conns", s.conns.Load(), "max", s.config.MaxConns)
		conn.Send(protocol.Failed(protocol.ConnLimit))
		return
	}

	conns := s.conns.Add(1)
	defer s.conns.Add(-1)
	slog.Info("connection established", "peer", conn.RemoteAddr(), "conns", conns)

	authenticated := false

	for {
		var request protocol.Request
		if err := conn.Recv(&request); err != nil {
			if status, ok := recvStatus(err); ok {
				slog.Warn("bad request", "peer", conn.RemoteAddr(), "err", err)
				if conn.Send(protocol.Failed(status)) != nil {
					break
				}
				continue
			}
			break
		}

		response := s.handle(&request, &authenticated)
		if err := conn.Send(response); err != nil {
			slog.Warn("failed to send response", "peer", conn.RemoteAddr(), "err", err)
			break
		}
	}

	slog.Info("connection closed", "peer", conn.RemoteAddr(), "conns", s.conns.Load()-1)
}

// framing/decoding errs get an error status. closed or corrupted stuff kills MERCIFULLY
func recvStatus(err error) (protocol.Status, bool) {
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed):
		return "", false
	case errors.Is(err, protocol.ErrTooLarge):
		return protocol.RequestTooLarge, true
	case errors.As(err, new(*net.OpError)):
		return "", false
	default:
		return protocol.BadRequest, true
	}
}

func (s *Server) handle(request *protocol.Request, authenticated *bool) protocol.Response {
	slog.Debug("request", "action", request.Action, "table", request.Table, "key", request.Key)

	switch request.Action {
	case protocol.Ping:
		return protocol.OK

	case protocol.Auth:
		if request.Username != s.config.Username || request.Password != s.config.Password {
			return protocol.Failed(protocol.Unauthorized)
		}
		*authenticated = true
		return protocol.OK
	}

	// everything past this point needs AUTH btw
	if !*authenticated {
		return protocol.Failed(protocol.Unauthorized)
	}

	switch request.Action {
	case protocol.ListTables:
		return protocol.Succeeded(map[string]any{"tables": s.db.Tables()})

	case protocol.InsertTable:
		table := make(protocol.Table, len(request.Contents))
		for key, insert := range request.Contents {
			table[key] = insert.Value()
		}
		return respond(s.db.CreateTable(request.Table, table))

	case protocol.GetTable:
		table, err := s.db.Table(request.Table)
		if err != nil {
			return respond(err)
		}
		return protocol.Succeeded(map[string]any{"table": table})

	case protocol.DeleteTable:
		s.db.DropTable(request.Table)
		return protocol.OK

	case protocol.List:
		keys, err := s.db.Keys(request.Table)
		if err != nil {
			return respond(err)
		}
		return protocol.Succeeded(map[string]any{"keys": keys})

	case protocol.Get:
		value, err := s.db.Get(request.Table, request.Key)
		if err != nil {
			return respond(err)
		}
		return protocol.Succeeded(map[string]any{
			"table": request.Table,
			"key":   request.Key,
			"value": value,
		})

	case protocol.Delete:
		s.db.Delete(request.Table, request.Key)
		return protocol.OK

	case protocol.Insert:
		insert := protocol.InsertValue{Data: request.Data, Lifetime: request.Lifetime}
		return respond(s.db.Insert(request.Table, request.Key, insert.Value()))

	default:
		return protocol.Failed(protocol.BadRequest)
	}
}

func respond(err error) protocol.Response {
	var status protocol.Status
	switch {
	case err == nil:
		return protocol.OK
	case errors.As(err, &status):
		return protocol.Failed(status)
	default:
		slog.Error("internal error", "err", err)
		return protocol.Failed(protocol.ServerError)
	}
}

func (s *Server) Autosave(interval time.Duration, done <-chan struct{}) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			slog.Info("autosaving")
			if err := s.db.Save(); err != nil {
				slog.Error("failed to save database", "err", err)
			}
		case <-done:
			return
		}
	}
}
