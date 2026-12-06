package handlers

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"path/filepath"
)

func folder() string {
	if s := os.Getenv("KB_FILES"); s != "" {
		return s
	}
	return "uploads"
}
func storeBlob(b []byte) (string, error) {
	key := fmt.Sprintf("%x", sha256.Sum256(b))
	f, err := os.CreateTemp(folder(), ".upload")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return key, os.Rename(f.Name(), filepath.Join(folder(), key))
}
func migrateFiles(ctx context.Context, p *pgxpool.Pool) error {
	if err := os.MkdirAll(folder(), 0700); err != nil {
		return err
	}
	for {
		var id int64
		var b []byte
		err := p.QueryRow(ctx, "select id,data from attachments where blob is null limit 1").Scan(&id, &b)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		key, err := storeBlob(b)
		if err != nil {
			return err
		}
		if _, err = p.Exec(ctx, "update attachments set blob=$1,size=$2,data=null where id=$3", key, len(b), id); err != nil {
			return err
		}
	}
}
