// quick abstraction to talk to a aCanyon server
package client

import (
	"crypto/tls"
	"net"
	"time"

	"canyon/protocol"
)

// match server default limit first
const DefaultMaxMessageSize = 8 * 1024 * 1024

type Client struct {
	conn *protocol.Conn
}

func Dial(address string) (*Client, error) {
	conn, err := net.Dial("tcp", address)
	if err != nil {
		return nil, err
	}
	return &Client{conn: protocol.NewConn(conn, DefaultMaxMessageSize)}, nil
}

// talk to Canyon over TLS.
func DialTLS(address string, config *tls.Config) (*Client, error) {
	conn, err := tls.Dial("tcp", address, config)
	if err != nil {
		return nil, err
	}
	return &Client{conn: protocol.NewConn(conn, DefaultMaxMessageSize)}, nil
}

func (c *Client) Close() error {
	return c.conn.Close()
}

// send a request, and wait for its response. the response is returned even if Canyon reports a failure.
func (c *Client) Do(request protocol.Request) (protocol.Response, error) {
	var response protocol.Response
	if err := c.conn.Send(request); err != nil {
		return response, err
	}
	if err := c.conn.Recv(&response); err != nil {
		return response, err
	}
	return response, response.Err()
}

// pong
func (c *Client) Ping() error {
	_, err := c.Do(protocol.Request{Action: protocol.Ping})
	return err
}

// authenticate first
func (c *Client) Auth(username, password string) error {
	_, err := c.Do(protocol.Request{
		Action:   protocol.Auth,
		Username: username,
		Password: password,
	})
	return err
}

func (c *Client) ListTables() ([]string, error) {
	response, err := c.Do(protocol.Request{Action: protocol.ListTables})
	return response.Tables(), err
}

// add a table, optionally with contents with string -> protocol.InsertValue. fails with AlreadyExists.
func (c *Client) CreateTable(table string, contents map[string]protocol.InsertValue) error {
	_, err := c.Do(protocol.Request{
		Action:   protocol.InsertTable,
		Table:    table,
		Contents: contents,
	})
	return err
}

// read a whole table
func (c *Client) GetTable(table string) (protocol.Table, error) {
	response, err := c.Do(protocol.Request{Action: protocol.GetTable, Table: table})
	return response.Table(), err
}

// unconditionally delete a table. this means it doesnt care if it exists or not.
func (c *Client) DeleteTable(table string) error {
	_, err := c.Do(protocol.Request{Action: protocol.DeleteTable, Table: table})
	return err
}

func (c *Client) List(table string) ([]string, error) {
	response, err := c.Do(protocol.Request{Action: protocol.List, Table: table})
	return response.Keys(), err
}

func (c *Client) Get(table, key string) (protocol.Value, error) {
	response, err := c.Do(protocol.Request{Action: protocol.Get, Table: table, Key: key})
	return response.Value(), err
}

// add a key that lives for a certain ttl. set ttl to 0 to make it never expire.
// it fails with AlreadyExists if the same key exists.
func (c *Client) Insert(table, key string, data any, ttl time.Duration) error {
	insert, err := protocol.NewInsertValue(data, ttl)
	if err != nil {
		return err
	}
	_, err = c.Do(protocol.Request{
		Action:   protocol.Insert,
		Table:    table,
		Key:      key,
		Data:     insert.Data,
		Lifetime: insert.Lifetime,
	})
	return err
}

// remove a key unconditionally.
func (c *Client) Delete(table, key string) error {
	_, err := c.Do(protocol.Request{Action: protocol.Delete, Table: table, Key: key})
	return err
}
