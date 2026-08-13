package protocol

import (
	"fmt"

	"github.com/vmihailenco/msgpack/v5"
	"github.com/vmihailenco/msgpack/v5/msgpcode"
)

// PING                     n/a
// AUTH                     username, pw
// LIST TABLE               n/a
// INSERT TABLE             table, contents (opt)
// GET TABLE                table
// DELETE TABLE             table
// LIST                     table
// GET / DELETE             table, key
// INSERT                   table, key, data, ttl (opt)
type Request struct {
	Action   Action
	Table    string
	Key      string
	Username string
	Password string
	Contents map[string]InsertValue // INSERT TABLE
	Data     any                    // INSERT
	Lifetime *uint64                // INSERT, sec
}

func (r Request) EncodeMsgpack(enc *msgpack.Encoder) error {
	fields := map[string]any{"action": string(r.Action)}

	switch r.Action {
	case Ping, ListTables:
	case Auth:
		fields["username"] = r.Username
		fields["password"] = r.Password
	case InsertTable:
		fields["table"] = r.Table
		fields["contents"] = r.Contents
	case GetTable, DeleteTable, List:
		fields["table"] = r.Table
	case Get, Delete:
		fields["table"] = r.Table
		fields["key"] = r.Key
	case Insert:
		fields["table"] = r.Table
		fields["key"] = r.Key
		fields["value"] = r.Data
		fields["lifetime"] = r.Lifetime
	default:
		// someones being funny
		return fmt.Errorf("unknown action %q", r.Action)
	}

	return enc.Encode(fields)
}

func (r *Request) DecodeMsgpack(dec *msgpack.Decoder) error {
	n, err := dec.DecodeMapLen()
	if err != nil {
		return err
	}

	// simplest way to do this. thanks to go its also fast
	for range n {
		field, err := dec.DecodeString()
		if err != nil {
			return err
		}

		switch field {
		case "action":
			var action string
			if action, err = dec.DecodeString(); err == nil {
				r.Action = Action(action)
			}
		case "table":
			r.Table, err = dec.DecodeString()
		case "key":
			r.Key, err = dec.DecodeString()
		case "username":
			r.Username, err = dec.DecodeString()
		case "password":
			r.Password, err = dec.DecodeString()
		case "contents":
			err = dec.Decode(&r.Contents)
		case "value":
			r.Data, err = decodeData(dec)
		case "lifetime":
			r.Lifetime, err = decodeOptUint(dec)
		default:
			err = dec.Skip()
		}

		if err != nil {
			return fmt.Errorf("field %q: %w", field, err)
		}
	}

	switch r.Action {
	case Ping, Auth, ListTables, InsertTable, GetTable, DeleteTable, List, Get, Delete, Insert:
		return nil
	default:
		return fmt.Errorf("unknown action %q", r.Action)
	}
}

// for:
// LIST TABLE               tables: []string
// LIST                     keys:   []string
// GET TABLE                table:  table
// GET                      table, key: string, value: value
type Response struct {
	Status  Status
	Payload map[string]any
}

// basic responses
var OK = Response{Status: Success}

func Failed(status Status) Response {
	return Response{Status: status}
}

func Succeeded(payload map[string]any) Response {
	return Response{Status: Success, Payload: payload}
}

func (r Response) Err() error {
	if r.Status == Success {
		return nil
	}
	return r.Status
}

func (s Status) Error() string {
	return string(s)
}

// actual responses

func (r Response) Tables() []string {
	return r.strings("tables")
}

func (r Response) Keys() []string {
	return r.strings("keys")
}

func (r Response) Table() Table {
	table, _ := r.Payload["table"].(Table)
	return table
}

func (r Response) Value() Value {
	value, _ := r.Payload["value"].(Value)
	return value
}

func (r Response) strings(field string) []string {
	values, _ := r.Payload[field].([]string)
	return values
}

func (r Response) EncodeMsgpack(enc *msgpack.Encoder) error {
	if err := enc.EncodeMapLen(1 + len(r.Payload)); err != nil {
		return err
	}
	if err := enc.EncodeString("status"); err != nil {
		return err
	}
	if err := enc.EncodeString(string(r.Status)); err != nil {
		return err
	}
	for field, value := range r.Payload {
		if err := enc.EncodeString(field); err != nil {
			return err
		}
		if err := enc.Encode(value); err != nil {
			return err
		}
	}
	return nil
}

func (r *Response) DecodeMsgpack(dec *msgpack.Decoder) error {
	n, err := dec.DecodeMapLen()
	if err != nil {
		return err
	}

	for range n {
		field, err := dec.DecodeString()
		if err != nil {
			return err
		}

		var value any
		switch field {
		case "status":
			var status string
			if status, err = dec.DecodeString(); err == nil {
				r.Status = Status(status)
			}
		case "table":
			// table name in GET
			value, err = decodeTableOrName(dec)
		case "value":
			var decoded Value
			if err = decoded.DecodeMsgpack(dec); err == nil {
				value = decoded
			}
		case "tables", "keys":
			var decoded []string
			if err = dec.Decode(&decoded); err == nil {
				value = decoded
			}
		default:
			value, err = dec.DecodeInterfaceLoose()
		}

		if err != nil {
			return fmt.Errorf("field %q: %w", field, err)
		}
		if value != nil {
			if r.Payload == nil {
				r.Payload = make(map[string]any, n-1)
			}
			r.Payload[field] = value
		}
	}

	return nil
}

func decodeTableOrName(dec *msgpack.Decoder) (any, error) {
	code, err := dec.PeekCode()
	if err != nil {
		return nil, err
	}
	if msgpcode.IsString(code) {
		return dec.DecodeString()
	}
	var table Table
	if err := dec.Decode(&table); err != nil {
		return nil, err
	}
	return table, nil
}
