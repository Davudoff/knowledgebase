package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/argon2"
	"os"
	"time"
)

func reset() error {
	p := os.Getenv("KB_NEW_PASSWORD")
	if len([]rune(p)) < 12 || len(p) > 1024 {
		return fmt.Errorf("invalid length")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, "host=127.0.0.1 port=15442 user=kb dbname=postgres sslmode=disable")
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	salt := rand.Text()
	hash := salt + hex.EncodeToString(argon2.IDKey([]byte(p), []byte(salt), 2, 19456, 1, 32))
	var id int64
	if err = tx.QueryRow(ctx, "update users set hash=$1 where login='admin' and role='admin' and not blocked returning id", hash).Scan(&id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "delete from sessions where uid=$1", id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "insert into audit(uid,action,target) values($1,'LOCAL password reset','admin')", id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func main() {
	if err := reset(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
