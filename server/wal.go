package server

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"canyon/protocol"

	"github.com/vmihailenco/msgpack/v5"
)

const maxRecordSize = 64 * 1024 * 1024

type walOp uint8

const (
	opCreateTable walOp = iota
	opDropTable
	opInsert
	opDelete
)

type walRecord struct {
	Op       walOp
	Table    string
	Key      string
	Value    *protocol.Value
	Contents protocol.Table
}

type WAL struct {
	path string
	mu   sync.Mutex
	file *os.File
}

func walPath(dbPath string) string {
	return dbPath + ".wal"
}

func replayWAL(path string, apply func(walRecord)) (int, error) {
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer file.Close()

	reader := bufio.NewReader(file)
	records := 0

	for {
		var header [4]byte
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			return records, nil
		}
		size := binary.BigEndian.Uint32(header[:])
		if size > maxRecordSize {
			return records, nil
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(reader, body); err != nil {
			return records, nil
		}
		var record walRecord
		if err := msgpack.Unmarshal(body, &record); err != nil {
			return records, nil
		}
		apply(record)
		records++
	}
}

func archiveWAL(path string) (string, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if info.Size() == 0 {
		return "", os.Remove(path)
	}
	archive := fmt.Sprintf("%s.recovered-%d", path, time.Now().Unix())
	return archive, os.Rename(path, archive)
}

func openWAL(path string) (*WAL, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &WAL{path: path, file: file}, nil
}

func (w *WAL) append(record walRecord) error {
	body, err := msgpack.Marshal(record)
	if err != nil {
		return err
	}
	frame := make([]byte, 4, 4+len(body))
	binary.BigEndian.PutUint32(frame, uint32(len(body)))
	frame = append(frame, body...)

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, err := w.file.Write(frame); err != nil {
		return err
	}
	return w.file.Sync()
}

func (w *WAL) reset() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if err := w.file.Truncate(0); err != nil {
		return err
	}
	return w.file.Sync()
}

func (w *WAL) close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	info, err := w.file.Stat()
	if err != nil {
		w.file.Close()
		return err
	}
	if err := w.file.Close(); err != nil {
		return err
	}
	if info.Size() == 0 {
		return os.Remove(w.path)
	}
	return nil
}
