package main

import (
	"errors"
	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/gin-gonic/gin"
)

func (s server) review(c *gin.Context) {
	var d catalog.Decision
	if err := c.ShouldBindJSON(&d); err != nil {
		bad(c, "审核请求格式错误")
		return
	}
	err := catalog.Review(c.Request.Context(), s.db, d)
	reviewResult(c, err, len(d.Items))
}
func reviewResult(c *gin.Context, err error, n int) {
	switch {
	case errors.Is(err, catalog.ErrDecision):
		bad(c, err.Error())
	case errors.Is(err, catalog.ErrConflict):
		c.JSON(409, gin.H{"error": err.Error()})
	case err != nil:
		fail(c, err)
	default:
		c.JSON(200, gin.H{"updated": n})
	}
}
