package middleware

import (
	"log"
	"net/http"
	"strings"
	"zeroone/db"
	"zeroone/model"

	"github.com/gin-gonic/gin"
)

// SiteVisit counts complete public HTML pages, excluding fragments and prefetch.
func SiteVisit() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if c.Request.Method != http.MethodGet || c.Writer.Status() != http.StatusOK ||
			c.FullPath() == "/home/feed" ||
			!strings.HasPrefix(c.Writer.Header().Get("Content-Type"), "text/html") ||
			strings.Contains(strings.ToLower(c.GetHeader("Purpose")+" "+c.GetHeader("Sec-Purpose")), "prefetch") {
			return
		}
		agent := strings.ToLower(c.Request.UserAgent())
		for _, crawler := range []string{"bot", "crawler", "spider", "slurp", "bingpreview"} {
			if strings.Contains(agent, crawler) {
				return
			}
		}
		if err := model.IncrementSiteVisit(db.DB); err != nil {
			log.Printf("记录站点访问失败: %v", err)
		}
	}
}
