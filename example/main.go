package main

import (
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"canyon/client"
	"canyon/protocol"
	"canyon/server"
)

const address = "127.0.0.1:6390"

func main() {
	slog.SetLogLoggerLevel(slog.LevelWarn)

	dir, err := os.MkdirTemp("", "canyon-example")
	check(err)
	defer os.RemoveAll(dir)

	config := server.DefaultConfig()
	config.Conn.Address = "127.0.0.1"
	config.Conn.Port = 6390

	db, err := server.OpenDB(filepath.Join(dir, "db.canyon"))
	check(err)

	go func() { check(server.New(config, db).Listen()) }()

	canyon, err := connect()
	check(err)
	defer canyon.Close()

	check(canyon.Ping())
	check(canyon.Auth(config.Username, config.Password))

	greeting, err := protocol.NewInsertValue("hello", 0)
	check(err)
	check(canyon.CreateTable("sessions", map[string]protocol.InsertValue{
		"greeting": greeting,
	}))

	check(canyon.Insert("sessions", "visits", int64(41), 0))
	check(canyon.Insert("sessions", "admin", true, 0))
	check(canyon.Insert("sessions", "tags", []any{"blue", "green"}, 0))
	check(canyon.Insert("sessions", "token", "abc123", 2*time.Second))

	if err := canyon.Insert("sessions", "visits", int64(42), 0); !errors.Is(err, protocol.AlreadyExists) {
		log.Fatalf("expected the key to already exist, got %v", err)
	}
	check(canyon.Delete("sessions", "visits"))
	check(canyon.Insert("sessions", "visits", int64(42), 0))

	tables, err := canyon.ListTables()
	check(err)
	fmt.Println("tables:", tables)

	keys, err := canyon.List("sessions")
	check(err)
	fmt.Println("keys:  ", keys)

	visits, err := canyon.Get("sessions", "visits")
	check(err)
	fmt.Println("visits:", visits.Data)

	token, err := canyon.Get("sessions", "token")
	check(err)
	fmt.Println("token: ", token.Data, "expires", token.Expiry.Format(time.TimeOnly))

	table, err := canyon.GetTable("sessions")
	check(err)
	for _, key := range keys {
		fmt.Printf("  %-8s %v\n", key, table[key].Data)
	}

	fmt.Println("waiting for the token to expire...")
	time.Sleep(2 * time.Second)
	if _, err := canyon.Get("sessions", "token"); !errors.Is(err, protocol.KeyExpired) {
		log.Fatalf("expected the key to be expired, got %v", err)
	}
	fmt.Println("token:  expired")

	check(canyon.DeleteTable("sessions"))

	check(db.Save())
	fmt.Println("saved to", db.Path())
}

func connect() (*client.Client, error) {
	var err error
	for range 20 {
		var canyon *client.Client
		if canyon, err = client.Dial(address); err == nil {
			return canyon, nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return nil, err
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
