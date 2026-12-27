package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/cuteLittleDevil-ai/homepilot/internal/mishop"
	"github.com/gin-gonic/gin"
)

// The local store snapshot is read-only and separate from published facts.
func shop(c *gin.Context) {
	raw, err := os.ReadFile(filepath.Join(mishop.DefaultDir, "snapshot.json"))
	if os.IsNotExist(err) {
		c.JSON(200, gin.H{"items": []mishop.Item{}})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	var snapshot mishop.Snapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, snapshot)
}
