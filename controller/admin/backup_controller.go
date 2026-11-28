package admin

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	logger "zeroone/pkg/logger"
	setting "zeroone/pkg/settings"
	"zeroone/pkg/webutil"

	"github.com/gin-gonic/gin"
)

const backupDir = "./backups"

type BackupController struct{}

func NewBackupController() *BackupController {
	os.MkdirAll(backupDir, 0755)
	return &BackupController{}
}

// 页面：备份列表
func (b *BackupController) Index(c *gin.Context) {
	c.HTML(http.StatusOK, "backup_list.html", gin.H{"active": "system_backup", "backups": listBackups()})
}

func listBackups() []gin.H {
	entries, _ := os.ReadDir(backupDir)
	var backups []gin.H
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		backups = append(backups, gin.H{"name": name, "size": fmt.Sprintf("%.2f KB", float64(info.Size())/1024), "time": info.ModTime().Format("2006-01-02 15:04:05")})
	}
	for i, j := 0, len(backups)-1; i < j; i, j = i+1, j-1 {
		backups[i], backups[j] = backups[j], backups[i]
	}
	return backups
}

// API: 创建备份
func (b *BackupController) Create(c *gin.Context) {
	// Use the live connection snapshot, including the runtime override. A
	// pending configuration must not change the database being backed up.
	config := *setting.MySQLSetting
	dbPass := config.Password

	filename := fmt.Sprintf("backup_%s.sql", time.Now().Format("20060102_150405"))
	backupPath, err := safeBackupPath(filename)
	if err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "备份路径非法"})
		return
	}

	args := []string{"--protocol=TCP", "--user=" + config.User, "--host=" + config.Host,
		"--port=" + strconv.Itoa(config.Port), "--", config.DBName}
	cmd := exec.Command(getDumpPath(), args...)
	cmd.Env = append(os.Environ(), "MYSQL_PWD="+dbPass)

	outfile, err := os.Create(backupPath)
	if err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "创建文件失败: " + err.Error()})
		return
	}
	defer outfile.Close()
	cmd.Stdout = outfile

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		outfile.Close()
		os.Remove(backupPath)
		realErrMsg := stderr.String()
		if realErrMsg == "" {
			realErrMsg = err.Error()
		}
		if dbPass != "" {
			realErrMsg = strings.ReplaceAll(realErrMsg, dbPass, "******")
		}
		logger.Errorf("数据库备份失败 file=%s err=%s", backupPath, realErrMsg)
		c.JSON(200, gin.H{"code": 500, "msg": fmt.Sprintf("备份失败: %s", realErrMsg)})
		return
	}

	logger.Operationf("数据库备份成功 file=%s", backupPath)
	webutil.SuccessMsg(c, "备份成功！文件已生成。")
}

// API: 删除备份
func (b *BackupController) Delete(c *gin.Context) {
	path, err := safeBackupPath(c.Param("name"))
	if err != nil {
		c.JSON(200, gin.H{"code": 400, "msg": "非法的文件名"})
		return
	}
	if err := os.Remove(path); err != nil {
		logger.Errorf("删除备份失败 file=%s err=%v", path, err)
		c.JSON(200, gin.H{"code": 500, "msg": "删除失败"})
		return
	}
	logger.Operationf("删除备份成功 file=%s", path)
	webutil.SuccessMsg(c, "删除成功")
}

// API: 下载备份
func (b *BackupController) Download(c *gin.Context) {
	name := c.Param("name")
	path, err := safeBackupPath(name)
	if err != nil {
		c.String(http.StatusForbidden, "Invalid filename")
		return
	}
	if _, err := os.Stat(path); err != nil {
		c.String(http.StatusNotFound, "File not found")
		return
	}
	baseName := filepath.Base(name)
	c.Header("Content-Disposition", "attachment; filename="+baseName)
	c.Header("Content-Type", "application/octet-stream")
	c.File(path)
}

func safeBackupPath(name string) (string, error) {
	baseName := filepath.Base(name)
	if baseName != name || baseName == "." || baseName == string(filepath.Separator) || !strings.HasSuffix(baseName, ".sql") {
		return "", fmt.Errorf("invalid backup filename")
	}
	cleanDir, err := filepath.Abs(backupDir)
	if err != nil {
		return "", err
	}
	cleanPath, err := filepath.Abs(filepath.Join(backupDir, baseName))
	if err != nil {
		return "", err
	}
	if cleanPath != filepath.Join(cleanDir, baseName) {
		return "", fmt.Errorf("invalid backup path")
	}
	return cleanPath, nil
}

// 辅助函数：智能获取 mysqldump 路径
func getDumpPath() string {
	path, err := exec.LookPath("mysqldump")
	if err == nil {
		return path
	}
	commonPaths := []string{"/usr/bin/mysqldump", "/usr/local/bin/mysqldump", "/opt/homebrew/opt/mysql-client/bin/mysqldump", "/usr/local/mysql/bin/mysqldump"}
	for _, p := range commonPaths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "mysqldump"
}
