package main

import (
	"errors"
	"github.com/cuteLittleDevil-ai/homepilot/internal/catalog"
	"github.com/gin-gonic/gin"
)

func (s server) preview(c *gin.Context) {
	p, err := catalog.Plan(c.Request.Context(), s.db)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, p)
}
func (s server) correctProduct(c *gin.Context) {
	var d catalog.ProductCorrection
	if c.ShouldBindJSON(&d) != nil {
		bad(c, "请检查修正资料")
		return
	}
	reviewResult(c, catalog.CorrectProduct(c.Request.Context(), s.db, d), 1)
}

func (s server) publish(c *gin.Context) {
	var d struct{ Token, Note string }
	if c.ShouldBindJSON(&d) != nil {
		bad(c, "无效发布请求")
		return
	}
	id, err := catalog.Publish(c.Request.Context(), s.db, d.Token, d.Note)
	if errors.Is(err, catalog.ErrPublish) {
		c.JSON(409, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, gin.H{"version": id})
}
func (s server) releases(c *gin.Context) {
	s.query(c, `select coalesce(json_agg(v order by release_id desc),'[]') from
 (select *, (select count(*) from catalog.devices d where d.release_id=r.release_id) devices,
 (select count(*) from catalog.device_capabilities a where a.release_id=r.release_id) caps
 from catalog.catalog_versions r) v`)
}
