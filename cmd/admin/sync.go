package main

import (
	"errors"
	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/gin-gonic/gin"
)

func (s server) sync(c *gin.Context) {
	var body struct{ Version int64 }
	if c.ShouldBindJSON(&body) != nil || body.Version < 1 {
		bad(c, "请选择已发布版本")
		return
	}
	counts, err := catalog.Sync(c.Request.Context(), s.db, body.Version)
	if errors.Is(err, catalog.ErrVersion) {
		c.JSON(404, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, counts)
}
