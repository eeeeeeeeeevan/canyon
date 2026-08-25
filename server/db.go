package server

// simple db.

import (
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"canyon/protocol"

	"github.com/vmihailenco/msgpack/v5"
)

type DB struct {
	path   string
	mu     sync.RWMutex
	tables map[string]protocol.Table
	wal    *WAL
}

func OpenDB(path string) (*DB, error) {
	db := &DB{path: path, tables: make(map[string]protocol.Table)}

	data, err := os.ReadFile(path)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return nil, err
	default:
		if err := msgpack.Unmarshal(data, &db.tables); err != nil {
			return nil, err
		}
	}

	logPath := walPath(path)
	records, err := replayWAL(logPath, db.apply)
	if err != nil {
		return nil, err
	}
	if records > 0 {
		slog.Info("replayed write ahead log", "path", logPath, "records", records)
	}

	if err := db.snapshot(); err != nil {
		return nil, err
	}
	archive, err := archiveWAL(logPath)
	if err != nil {
		return nil, err
	}
	if archive != "" {
		slog.Info("kept the recovered log", "path", archive)
	}

	if db.wal, err = openWAL(logPath); err != nil {
		return nil, err
	}
	return db, nil
}

func (db *DB) Path() string {
	return db.path
}

func (db *DB) Close() error {
	return db.wal.close()
}

// write the db out; replace the file atomically.
func (db *DB) Save() error {
	db.mu.Lock()
	defer db.mu.Unlock()

	if err := db.snapshot(); err != nil {
		return err
	}
	return db.wal.reset()
}

func (db *DB) snapshot() error {
	data, err := msgpack.Marshal(db.tables)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(db.path), 0o755); err != nil {
		return err
	}
	temp := db.path + ".tmp"
	if err := writeSynced(temp, data); err != nil {
		return err
	}
	if err := os.Rename(temp, db.path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(db.path))
}

func (db *DB) Tables() []string {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return sorted(db.tables)
}

func (db *DB) CreateTable(name string, contents protocol.Table) error {
	db.mu.Lock()
	defer db.mu.Unlock()

	if _, ok := db.tables[name]; ok {
		return protocol.AlreadyExists
	}
	if contents == nil {
		contents = make(protocol.Table)
	}
	if err := db.wal.append(walRecord{Op: opCreateTable, Table: name, Contents: contents}); err != nil {
		return err
	}
	db.tables[name] = contents
	return nil
}

func (db *DB) DropTable(name string) error {
	db.mu.Lock()
	defer db.mu.Unlock()

	if _, ok := db.tables[name]; !ok {
		return nil
	}
	if err := db.wal.append(walRecord{Op: opDropTable, Table: name}); err != nil {
		return err
	}
	delete(db.tables, name)
	return nil
}

func (db *DB) Table(name string) (protocol.Table, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	table, ok := db.tables[name]
	if !ok {
		return nil, protocol.NoSuchTable
	}
	copied := make(protocol.Table, len(table))
	for key, value := range table {
		copied[key] = value
	}
	return copied, nil
}

func (db *DB) Keys(name string) ([]string, error) {
	db.mu.RLock()
	defer db.mu.RUnlock()

	table, ok := db.tables[name]
	if !ok {
		return nil, protocol.NoSuchTable
	}
	return sorted(table), nil
}

func (db *DB) Get(name, key string) (protocol.Value, error) {
	db.mu.RLock()
	table, ok := db.tables[name]
	if !ok {
		db.mu.RUnlock()
		return protocol.Value{}, protocol.NoSuchTable
	}
	value, ok := table[key]
	db.mu.RUnlock()

	switch {
	case !ok:
		return protocol.Value{}, protocol.NoSuchKey
	case value.Expired():
		db.evict(name, key)
		return protocol.Value{}, protocol.KeyExpired
	default:
		return value, nil
	}
}

func (db *DB) Insert(name, key string, value protocol.Value) error {
	db.mu.Lock()
	defer db.mu.Unlock()

	table, ok := db.tables[name]
	if !ok {
		return protocol.NoSuchTable
	}
	if _, ok := table[key]; ok {
		return protocol.AlreadyExists
	}
	if err := db.wal.append(walRecord{Op: opInsert, Table: name, Key: key, Value: &value}); err != nil {
		return err
	}
	table[key] = value
	return nil
}

func (db *DB) Delete(name, key string) error {
	db.mu.Lock()
	defer db.mu.Unlock()

	table, ok := db.tables[name]
	if !ok {
		return nil
	}
	if _, ok := table[key]; !ok {
		return nil
	}
	if err := db.wal.append(walRecord{Op: opDelete, Table: name, Key: key}); err != nil {
		return err
	}
	delete(table, key)
	return nil
}

func (db *DB) evict(name, key string) {
	db.mu.Lock()
	defer db.mu.Unlock()

	if value, ok := db.tables[name][key]; ok && value.Expired() {
		delete(db.tables[name], key)
	}
}

func (db *DB) apply(record walRecord) {
	switch record.Op {
	case opCreateTable:
		table, ok := db.tables[record.Table]
		if !ok {
			table = make(protocol.Table)
			db.tables[record.Table] = table
		}
		for key, value := range record.Contents {
			table[key] = value
		}
	case opDropTable:
		delete(db.tables, record.Table)
	case opInsert:
		if table, ok := db.tables[record.Table]; ok {
			table[record.Key] = *record.Value
		}
	case opDelete:
		if table, ok := db.tables[record.Table]; ok {
			delete(table, record.Key)
		}
	}
}

func writeSynced(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func sorted[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
