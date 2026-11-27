//go:build tools

// Package deps pins every approved third-party dependency (docs/03-TRD.md)
// so go.mod/go.sum stay complete while modules are developed in parallel.
// Adding a dependency requires a license review entry in docs/LICENSES.md.
package deps

import (
	_ "cel.dev/cel-go/cel"
	_ "github.com/SherClockHolmes/webpush-go"
	_ "github.com/anthropics/anthropic-sdk-go/v2" // optional AI assistant (ADR-015)
	_ "github.com/arran4/golang-ical"
	_ "github.com/coder/websocket"
	_ "github.com/coreos/go-oidc/v3/oidc"
	_ "github.com/go-chi/chi/v5"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/google/uuid"
	_ "github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/minio/minio-go/v7"
	_ "github.com/minio/minio-go/v7/pkg/credentials"
	_ "github.com/pquerna/otp/totp"
	_ "github.com/pressly/goose/v3"
	_ "github.com/prometheus/client_golang/prometheus"
	_ "github.com/prometheus/client_golang/prometheus/promhttp"
	_ "github.com/teambition/rrule-go"
	_ "github.com/xuri/excelize/v2"
	_ "golang.org/x/crypto/argon2"
	_ "golang.org/x/crypto/pbkdf2"
	_ "golang.org/x/oauth2"
	_ "golang.org/x/text/encoding/simplifiedchinese" // jt808 GBK text (BSD-3-Clause)
	_ "golang.org/x/time/rate"
	_ "gopkg.in/yaml.v3"
)
