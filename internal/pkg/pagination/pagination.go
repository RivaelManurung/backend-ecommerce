// Package pagination parses list query parameters and builds response meta.
package pagination

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	defaultLimit = 20
	maxLimit     = 100
)

// Query captures the common list parameters shared by every paginated endpoint.
type Query struct {
	Page   int
	Limit  int
	Search string
	Sort   string
	Order  string // "asc" | "desc"
}

// Offset is the zero-based offset for the current page.
func (q Query) Offset() int { return (q.Page - 1) * q.Limit }

// Desc reports whether the order is descending.
func (q Query) Desc() bool { return q.Order != "asc" }

// Parse reads page/limit/search/sort/order from the request, applying defaults
// and clamping limit to a safe range.
func Parse(c *gin.Context, defaultSort string) Query {
	page, _ := strconv.Atoi(c.Query("page"))
	if page < 1 {
		page = 1
	}

	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}

	sort := strings.TrimSpace(c.Query("sort"))
	if sort == "" {
		sort = defaultSort
	}

	order := strings.ToLower(strings.TrimSpace(c.Query("order")))
	if order != "asc" {
		order = "desc"
	}

	return Query{
		Page:   page,
		Limit:  limit,
		Search: strings.TrimSpace(c.Query("search")),
		Sort:   sort,
		Order:  order,
	}
}

// Meta is the pagination block embedded in list responses.
type Meta struct {
	Pagination Info `json:"pagination"`
}

type Info struct {
	Page       int `json:"page"`
	Limit      int `json:"limit"`
	Total      int `json:"total"`
	TotalPages int `json:"totalPages"`
}

// BuildMeta computes the meta block for a result set.
func BuildMeta(q Query, total int) Meta {
	totalPages := 0
	if q.Limit > 0 {
		totalPages = (total + q.Limit - 1) / q.Limit
	}
	return Meta{Pagination: Info{Page: q.Page, Limit: q.Limit, Total: total, TotalPages: totalPages}}
}
