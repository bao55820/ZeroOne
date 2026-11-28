package admin

/*
SystemController 处理后台系统相关操作，如仪表盘展示
*/
import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type SystemController struct{}

func NewSystemController() *SystemController {
	return &SystemController{}
}

// Index 后台仪表盘
func (s *SystemController) Index(c *gin.Context) {
	c.HTML(http.StatusOK, "index.html", gin.H{"active": "dashboard"})
}
