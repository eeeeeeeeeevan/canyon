package protocol

import (
	"fmt"
	"time"

	"github.com/vmihailenco/msgpack/v5"
	"github.com/vmihailenco/msgpack/v5/msgpcode"
)

type Status string

const (
	Success          Status = "Success"
	ConnLimit        Status = "Too many connections"
	BadRequest       Status = "Malformed request"
	ServerError      Status = "Server error"
	RequestTooLarge  Status = "Request too large"
	ResponseTooLarge Status = "Response too large"
	Unauthorized     Status = "Unauthorized"
	PermissionDenied Status = "Permission denied"
	AlreadyExists    Status = "Already exists"
	NoSuchTable      Status = "No such table"
	NoSuchKey        Status = "No such key"
	KeyExpired       Status = "Key expired"
)

type Action string

const (
	Ping        Action = "PING"
	Auth        Action = "AUTH"
	ListTables  Action = "LIST TABLE"
	InsertTable Action = "INSERT TABLE"
	GetTable    Action = "GET TABLE"
	DeleteTable Action = "DELETE TABLE"
	List        Action = "LIST"
	Get         Action = "GET"
	Delete      Action = "DELETE"
	Insert      Action = "INSERT"
)

type Table map[string]Value

// simple stored value, plus ttl.
type Value struct {
	Data   any
	Expiry *time.Time
}

func (v Value) Expired() bool {
	return v.Expiry != nil && !v.Expiry.After(time.Now())
}

func (v Value) EncodeMsgpack(enc *msgpack.Encoder) error {
	if err := enc.EncodeArrayLen(2); err != nil {
		return err
	}
	if err := enc.Encode(v.Data); err != nil {
		return err
	}
	if v.Expiry == nil {
		return enc.EncodeNil()
	}
	return enc.EncodeUint(uint64(v.Expiry.Unix()))
}

func (v *Value) DecodeMsgpack(dec *msgpack.Decoder) error {
	if err := decodeArrayLen(dec, 2); err != nil {
		return err
	}
	data, err := decodeData(dec)
	if err != nil {
		return err
	}
	secs, err := decodeOptUint(dec)
	if err != nil {
		return err
	}
	v.Data = data
	if secs != nil {
		t := time.Unix(int64(*secs), 0)
		v.Expiry = &t
	}
	return nil
}

func NewValue(data any, ttl time.Duration) (Value, error) {
	data, err := checkData(data)
	if err != nil {
		return Value{}, err
	}
	v := Value{Data: data}
	if ttl > 0 {
		t := time.Now().Add(ttl)
		v.Expiry = &t
	}
	return v, nil
}

type InsertValue struct {
	Data     any
	Lifetime *uint64
}

func (i InsertValue) Value() Value {
	v := Value{Data: i.Data}
	if i.Lifetime != nil {
		t := time.Now().Add(time.Duration(*i.Lifetime) * time.Second)
		v.Expiry = &t
	}
	return v
}

func (i InsertValue) EncodeMsgpack(enc *msgpack.Encoder) error {
	if err := enc.EncodeArrayLen(2); err != nil {
		return err
	}
	if err := enc.Encode(i.Data); err != nil {
		return err
	}
	if i.Lifetime == nil {
		return enc.EncodeNil()
	}
	return enc.EncodeUint(*i.Lifetime)
}

func (i *InsertValue) DecodeMsgpack(dec *msgpack.Decoder) error {
	if err := decodeArrayLen(dec, 2); err != nil {
		return err
	}
	data, err := decodeData(dec)
	if err != nil {
		return err
	}
	if i.Lifetime, err = decodeOptUint(dec); err != nil {
		return err
	}
	i.Data = data
	return nil
}

func NewInsertValue(data any, ttl time.Duration) (InsertValue, error) {
	data, err := checkData(data)
	if err != nil {
		return InsertValue{}, err
	}
	i := InsertValue{Data: data}
	if ttl > 0 {
		secs := uint64(ttl / time.Second)
		i.Lifetime = &secs
	}
	return i, nil
}

// STORED DATA

// canyon defines data to either be a string, an int64/uint64, a float64, a bool, or an equivalent array.

// normalize v to the types listed above, or error with a reason
func checkData(v any) (any, error) {
	switch v := v.(type) {
	case string, int64, uint64, float64, bool:
		return v, nil
	case []byte:
		return string(v), nil
	case int:
		return int64(v), nil
	case int32:
		return int64(v), nil
	case uint:
		return uint64(v), nil
	case uint32:
		return uint64(v), nil
	case float32:
		return float64(v), nil
	case []any:
		out := make([]any, len(v))
		for i, elem := range v {
			checked, err := checkData(elem)
			if err != nil {
				return nil, err
			}
			out[i] = checked
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%T is not a storable value", v)
	}
}

func decodeData(dec *msgpack.Decoder) (any, error) {
	v, err := dec.DecodeInterfaceLoose()
	if err != nil {
		return nil, err
	}
	return checkData(v)
}

func decodeOptUint(dec *msgpack.Decoder) (*uint64, error) {
	if ok, err := decodeNil(dec); err != nil || ok {
		return nil, err
	}
	n, err := dec.DecodeUint64()
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// consume the next value if nil
func decodeNil(dec *msgpack.Decoder) (bool, error) {
	code, err := dec.PeekCode()
	if err != nil {
		return false, err
	}
	if code != msgpcode.Nil {
		return false, nil
	}
	return true, dec.DecodeNil()
}

func decodeArrayLen(dec *msgpack.Decoder, want int) error {
	n, err := dec.DecodeArrayLen()
	if err != nil {
		return err
	}
	if n != want {
		return fmt.Errorf("expected an array of %d elements, got %d", want, n)
	}
	return nil
}
