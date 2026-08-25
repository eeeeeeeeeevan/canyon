# canyon

Battle-tested, fault tolerant, in memory kv cache for fast storage and simple retrieval. supports TLS and compression. used on systems that require extreme caching and mass, ephemeral data storage for lookups. this is all you need:

```go
canyon, err := client.Dial("ip:port") // where are you running canyon?
defer canyon.Close()

canyon.Auth("admin", "coolpassword")
canyon.CreateTable("users", nil)
canyon.Insert("users", "john", 19, 0) // never expires if you set 0; or n * time.Second, etc. for platforms that hoard massive amounts of data and feature lookups, i usually do 6-hour caching.
value, err := canyon.Get("users", "john")
fmt.Println(value.Data, value.Expiry)
```



## Try it

```sh
go run ./example     
go run ./cmd/canyon # the server
go test ./...
```

Optionally, run it in docker.

## Model

A db holds named tables. a table holds the kv pairs. values can be string, int64, uint64, float64, bool, or an array of those. most notably, keys cannot be overwritten. to replace stuff, delete it first.

the db is in msgpack, written to a flatfile per an interval (see autosave_interval) and on shutdown/SIGTERM/SIGINT.

transactions are appended to a WAL and fsync'd before it goes into memory for redundancy.

## Usage
see above for basic usage, or look at ./example/main.go.


failures come back as a `protocol.Status` so we can handle them as ordinary errs:
```go
if x, err := canyon.Get("users", "foobar"); errors.Is(err, protocol.KeyExpired) {
    panic("oh no")
}
```

## Frame format

Each message has a 5-byte header, an optional 4-byte compression field (cmpfield), and a messagepack body.
below is a shitty illustration i drew:

<img src="fmt.svg">

the compression byte (cmpbyte) is one of the following:
- lz4 (1)
- zstd (2)
- snappy (4)
- brotli (8)
- deflate (16)
- zlib (32)
- gzip (64)
- lzw (128)

A request is a map with the op under `action`, as shown below:
```
PING // unauthenticated
AUTH name, pass
LIST TABLE
INSERT TABLE table, ?contents
GET TABLE table
DELETE TABLE table
LIST table
GET table, key
DELETE table, key
INSERT table, key, value, ?ttl
```

A response is a map with a `status`, alongside `tables` for `LIST TABLE`, `keys` for `LIST`, `table` for `GET TABLE`,
and `key`, `value` for `GET`.


## Configuration

`config.toml` is the default configuration file. it is read from the user config directory (optionally elsewhere with `-c`) and written with defaults on first run. the database's path can be in a specific directory with `-d` under the name `db.canyon`. you can also set `CANYON_LOG` for additional metrics.

here is a simple example:

```toml
autosave_interval = 60
username = "admin"
password = "password"
max_conns = 10000
max_message_size = 8388608
compress_threshold = 131072

[conn]
enabled = true
address = "0.0.0.0"
port = 6380
tls = false

[tls]
cert = ""
key = ""
```

## Roadmap
- [ ] LRU eviction
- [ ] WAL
- [ ] (maybe) background ttl
- [ ] Shards (just take old code and put it here)
