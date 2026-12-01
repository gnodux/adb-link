package services

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/gnodux/adb-link/internal/dialects"
	"github.com/gnodux/adb-link/internal/models"
)

// ValidateDatasource verifies an unregistered datasource config by opening a
// throwaway connection, pinging it and closing it. Nothing is cached, so a
// broken config never becomes visible through the datasource listing.
func (cs *ConnectionService) ValidateDatasource(ctx context.Context, cfg *models.DatasourceConfig) error {
	if cfg == nil {
		return fmt.Errorf("datasource config is required")
	}
	if IsNonSQLType(cfg.Type) {
		client, err := newNonSQLClient(cfg)
		if err != nil {
			return err
		}
		defer client.Close()
		return client.Ping(ctx)
	}
	dialect, err := dialects.GetDialect(cfg.Type)
	if err != nil {
		return err
	}
	dsn := dialect.BuildDSN(cfg, cfg.Connection.DefaultDatabase)
	conn, err := sql.Open(driverNameFor(cfg.Type), dsn)
	if err != nil {
		return err
	}
	defer conn.Close()

	timeout := 5 * time.Second
	if v, ok := cfg.Options["connect_timeout"]; ok {
		if seconds, ok := toFloat(v); ok && seconds > 0 {
			timeout = time.Duration(seconds * float64(time.Second))
		}
	}
	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return conn.PingContext(pingCtx)
}
