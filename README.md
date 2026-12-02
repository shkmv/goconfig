# goconfig

Load YAML, .env files, environment variables, and etcd keys into Go structs.
Later sources override earlier ones. Use `config` tags to select keys,
`required:"true"` to require them, and `secret:"true"` to mask them in logs.

## Installation

```bash
go get github.com/shkmv/goconfig
```

## Builder

```go
package main

import (
	"fmt"
	"log"

	"github.com/shkmv/goconfig"
)

type ServerConfig struct {
	Port   int    `config:"port" required:"true"`
	DBHost string `config:"db.host" required:"true"`
	DBPass string `config:"db.pass" secret:"true"`
}

func main() {
	var cfg ServerConfig
	err := goconfig.New().
		FromFile("server-config.yaml").
		FromDotEnv(".env").
		FromEnv("APP_").
		Bind(&cfg)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(cfg.Port)
}
```

A YAML file contains one document. Dotted tags such as `db.host` address
nested keys. Required children in nested struct values are checked even if
their section is missing. A nested pointer whose section is absent or null
is optional unless the field itself requires the key.

## Generics

```go
package main

import (
	"fmt"
	"log"

	"github.com/shkmv/goconfig"
)

type ServerConfig struct {
	Port int `config:"port" required:"true"`
}

func main() {
	cfg, err := goconfig.Load[ServerConfig](
		goconfig.WithFile("server-config.yaml"),
		goconfig.WithDotEnv(".env"),
		goconfig.WithEnv("APP_"),
	)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(cfg.Port)
}
```

## Secrets masking

Use `goconfig.MaskedJSON(cfg)` or `goconfig.MaskedMap(cfg)` when logging
configuration. A field tagged `secret:"true"` becomes `"***"`. Tagging a
nested struct or pointer masks that whole field.

## .env format

Put one `KEY=VALUE` assignment on each line. A leading `export` is optional.
An unescaped `#` outside a quoted value starts a comment. Single and double
quotes can enclose values, and the parser recognizes `\n`, `\t`, `\r`,
`\#`, and `\\`.

Like environment variables, .env keys are lowercased and underscores become
dots. For example, `DB_HOST` becomes `db.host`. With `FromEnv("APP_")`,
`APP_DB_HOST` becomes the same key.

## etcd and live reload

`FromEtcd` reads a directory prefix. For example, `/config/db/host` under
`/config` becomes `db.host`. Authenticated endpoints require TLS. Close the
builder when finished to release its etcd clients.

`Bind` loads a single snapshot. For live reload, use `Watch` with a
cancelable context and a callback that hands the new value to readers safely.
It delivers the initial configuration before updates and returns any watch
or validation error. A rejected update leaves the last published value in place.

```go
func watchConfig(ctx context.Context, current *atomic.Pointer[ServerConfig]) error {
	cfg := goconfig.New().
		FromEtcd([]string{"https://etcd.example.com:2379"}, "/config", "", "").
		FromEnv("APP_")
	defer cfg.Close()

	return goconfig.Watch(ctx, cfg, func(next ServerConfig) {
		current.Store(&next)
	})
}
```

The example uses `context` and `sync/atomic` from the standard library.
Readers can use `current.Load()` after the initial value is published.

## Tests

Run `go test -race ./...`. If the `etcd` binary is on `PATH`, the integration
test starts its own temporary server with a private Unix client socket.
