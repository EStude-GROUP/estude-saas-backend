package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/config"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Open(dsn string) (*gorm.DB, error) {
	if os.Getenv("APP_ENV") == "production" {
		u, err := url.Parse(dsn)
		if err != nil || u.Query().Get("sslmode") != "verify-full" {
			return nil, errors.New("production databases require sslmode=verify-full")
		}
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{
		PrepareStmt: false, SkipDefaultTransaction: true,
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, errors.New("cannot open PostgreSQL; verify credentials, TLS and connectivity")
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(config.PoolSize())
	pool.SetMaxIdleConns(config.PoolSize())
	pool.SetConnMaxLifetime(30 * time.Minute)
	pool.SetConnMaxIdleTime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.PingContext(ctx); err != nil {
		pool.Close()
		return nil, errors.New("PostgreSQL connectivity check failed")
	}
	return db, nil
}

func Close(db *gorm.DB) {
	if pool, err := db.DB(); err == nil {
		_ = pool.Close()
	}
}

// Separate mode requires restricted runtime roles. Local single mode accepts
// only the configured shared login; the control plane always stays restricted.
func CheckRuntimeRole(ctx context.Context, db *gorm.DB, expected string) error {
	single, err := config.SingleDatabaseRole()
	if err != nil {
		return err
	}
	sharedUser := ""
	if single && (expected == "estude_api" || expected == "estude_worker" || expected == "estude_dispatcher") {
		dsn, err := config.DatabaseDSN("")
		if err != nil {
			return err
		}
		u, err := url.Parse(dsn)
		if err != nil || u.User == nil || u.User.Username() == "" {
			return errors.New("single database mode requires an explicit database user")
		}
		sharedUser = u.User.Username()
	}
	var role struct {
		Name                                         string
		Super, CreateRole, CreateDB, Inherit, Bypass bool
	}
	err = db.WithContext(ctx).Raw(`SELECT rolname AS name, rolsuper AS super, rolcreaterole AS create_role,
		rolcreatedb AS create_db, rolinherit AS inherit, rolbypassrls AS bypass FROM pg_roles WHERE rolname = current_user`).Scan(&role).Error
	if err != nil {
		return err
	}
	if sharedUser != "" {
		if role.Name != sharedUser {
			return errors.New("database login does not match the configured shared user")
		}
		return nil
	}
	if role.Name != expected || role.Super || role.CreateRole || role.CreateDB || role.Inherit || role.Bypass {
		return fmt.Errorf("unsafe runtime database role; expected restricted %s", expected)
	}
	return nil
}
