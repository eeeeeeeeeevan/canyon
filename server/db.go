package server

// simple db.

import (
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
}

func OpenDB(path string) (*DB, error) {
	db := &DB{path: path, tables: make(map[string]protocol.Table)}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return db, db.Save()
	}
	if err != nil {
		return nil, err
	}
	if err := msgpack.Unmarshal(data, &db.tables); err != nil {
		return nil, err
	}
	return db, nil
}

func (db *DB) Path() string {
	return db.path
}

// write the db out; replace the file atomically.
func (db *DB) Save() error {
	db.mu.RLock()
	// defer db.mu.RUnlock()
	data, err := msgpack.Marshal(db.tables)
	db.mu.RUnlock()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(db.path), 0o755); err != nil {
		return err
	}
	temp := db.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(temp, db.path)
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
	db.tables[name] = contents
	return nil
}

func (db *DB) DropTable(name string) {
	db.mu.Lock()
	defer db.mu.Unlock()
	delete(db.tables, name)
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
	table[key] = value
	return nil
}

func (db *DB) Delete(name, key string) {
	db.mu.Lock()
	defer db.mu.Unlock()
	delete(db.tables[name], key)
}

func (db *DB) evict(name, key string) {
	db.mu.Lock()
	defer db.mu.Unlock()

	if value, ok := db.tables[name][key]; ok && value.Expired() {
		delete(db.tables[name], key)
	}
}

func sorted[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
