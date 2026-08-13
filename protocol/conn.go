package protocol

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"

	"canyon/compression"

	"github.com/vmihailenco/msgpack/v5"
)

// u32le -> length
// u8 -> cmpbyte
// u32 -> length of decompressed
// obviously, u32 of decomp len has to be checked to prevent buffer overread vulns.
const headerSize = 5

var ErrTooLarge = errors.New("message too large")

// a single conn to canyon
type Conn struct {
	conn net.Conn
	buf  *bufio.Reader
	max  int
}

func NewConn(conn net.Conn, max int) *Conn {
	return &Conn{conn: conn, buf: bufio.NewReader(conn), max: max}
}

func (c *Conn) Send(msg any) error {
	return c.SendCompressed(msg, compression.None)
}

func (c *Conn) SendCompressed(msg any, mode compression.Mode) error {
	body, err := msgpack.Marshal(msg)
	if err != nil {
		return err
	}
	if len(body) > c.max {
		return ErrTooLarge
	}

	header := make([]byte, headerSize, headerSize+4)
	header[4] = byte(mode)

	if mode == compression.None {
		binary.LittleEndian.PutUint32(header, uint32(len(body)))
	} else {
		size := len(body)
		if body, err = compression.Compress(body, mode); err != nil {
			return err
		}
		binary.LittleEndian.PutUint32(header, uint32(len(body)))
		header = binary.LittleEndian.AppendUint32(header, uint32(size))
	}

	if _, err := c.conn.Write(append(header, body...)); err != nil {
		return err
	}
	return nil
}

func (c *Conn) Recv(msg any) error {
	var header [headerSize]byte
	if _, err := io.ReadFull(c.buf, header[:]); err != nil {
		return err
	}

	compressedSize := int(binary.LittleEndian.Uint32(header[:4]))
	if compressedSize > c.max {
		return ErrTooLarge
	}

	if header[4] == byte(compression.None) {
		body := make([]byte, compressedSize)
		if _, err := io.ReadFull(c.buf, body); err != nil {
			return err
		}
		return msgpack.Unmarshal(body, msg)
	}

	mode, err := compression.ParseMode(header[4])
	if err != nil {
		return err
	}
	var full [4]byte
	if _, err := io.ReadFull(c.buf, full[:]); err != nil {
		return err
	}
	decompressedSize := int(binary.LittleEndian.Uint32(full[:]))
	if decompressedSize > c.max {
		return ErrTooLarge
	}

	compressed := make([]byte, compressedSize)
	if _, err := io.ReadFull(c.buf, compressed); err != nil {
		return err
	}
	body, err := compression.Decompress(compressed, decompressedSize, mode)
	if err != nil {
		return err
	}
	return msgpack.Unmarshal(body, msg)
}

func (c *Conn) RemoteAddr() net.Addr {
	return c.conn.RemoteAddr()
}

func (c *Conn) Close() error {
	return c.conn.Close()
}
