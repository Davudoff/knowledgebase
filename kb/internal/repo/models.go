package repo

import (
	"errors"
	"time"
)

var ErrNotFound = errors.New("not found")

type Category struct {
	ID       int64
	Name     string
	Articles int
}

type Article struct {
	ID           int64
	Title        string
	BodyMD       string
	CategoryID   *int64
	CategoryName string
	Tags         []string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Snippet      string // фрагмент с подсветкой, заполняется только в поиске
}

type ArticleInput struct {
	Title      string
	BodyMD     string
	CategoryID *int64
	Tags       []string
}

type ListFilter struct {
	CategoryID *int64
	Tag        string
	Limit      int
	Offset     int
}
