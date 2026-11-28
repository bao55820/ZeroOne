package setting

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
)

// MySQLConf 对应 yaml 中的 mysql 节点
type MySQLConf struct {
	Host     string `mapstructure:"host" json:"host"`
	Port     int    `mapstructure:"port" json:"port"`
	User     string `mapstructure:"user" json:"user"`
	Password string `mapstructure:"password" json:"password"`
	DBName   string `mapstructure:"dbname" json:"dbname"`
}

// RedisConf 对应 yaml 中的 redis 节点
type RedisConf struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

// AppConf 对应 yaml 中的 app 节点
type AppConf struct {
	BasePath string `mapstructure:"base_path"`
}

// 全局配置变量，供全项目直接调取
var (
	MySQLSetting = &MySQLConf{}
	RedisSetting = &RedisConf{}
	AppSetting   = &AppConf{}
	RuntimePath  string
	MySQLSource  string
)

func Init() error {
	vp := viper.New()
	vp.SetConfigName("config")
	vp.SetConfigType("yaml")
	vp.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	vp.AutomaticEnv()

	vp.AddConfigPath("config/")
	vp.AddConfigPath("../config/")
	vp.AddConfigPath("../../config/")
	vp.AddConfigPath(".")

	if err := vp.ReadInConfig(); err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}

	bindEnv(vp)

	if err := vp.UnmarshalKey("mysql", MySQLSetting); err != nil {
		return fmt.Errorf("解析 MySQL 配置失败: %w", err)
	}
	// UnmarshalKey uses a sub-Viper and does not reliably apply the parent
	// instance's explicit environment bindings. Resolve each known key here.
	*MySQLSetting = MySQLConf{
		Host: vp.GetString("mysql.host"), Port: vp.GetInt("mysql.port"),
		User: vp.GetString("mysql.user"), Password: vp.GetString("mysql.password"),
		DBName: vp.GetString("mysql.dbname"),
	}
	if err := vp.UnmarshalKey("redis", RedisSetting); err != nil {
		return fmt.Errorf("解析 Redis 配置失败: %w", err)
	}
	if err := vp.UnmarshalKey("app", AppSetting); err != nil {
		return fmt.Errorf("解析 App 配置失败: %w", err)
	}
	AppSetting.BasePath = strings.TrimSpace(vp.GetString("app.base_path"))

	root := filepath.Dir(vp.ConfigFileUsed())
	if filepath.Base(root) == "config" {
		root = filepath.Dir(root)
	}
	RuntimePath, _ = filepath.Abs(filepath.Join(root, ".runtime.json"))
	MySQLSource = "config/config.yaml / MYSQL_* 环境变量"
	stored, err := ReadRuntime(RuntimePath)
	if err != nil {
		return err
	}
	if stored.MySQL != nil {
		if err := ValidateMySQL(*stored.MySQL); err != nil {
			return fmt.Errorf("运行环境 MySQL 配置无效: %w", err)
		}
		*MySQLSetting = *stored.MySQL
		MySQLSource = ".runtime.json（优先于 MYSQL_* 环境变量）"
	}
	return nil
}

func bindEnv(vp *viper.Viper) {
	_ = vp.BindEnv("mysql.host", "MYSQL_HOST")
	_ = vp.BindEnv("mysql.port", "MYSQL_PORT")
	_ = vp.BindEnv("mysql.user", "MYSQL_USER")
	_ = vp.BindEnv("mysql.password", "MYSQL_PASSWORD")
	_ = vp.BindEnv("mysql.dbname", "MYSQL_DBNAME")
	_ = vp.BindEnv("redis.host", "REDIS_HOST")
	_ = vp.BindEnv("redis.port", "REDIS_PORT")
	_ = vp.BindEnv("redis.password", "REDIS_PASSWORD")
	_ = vp.BindEnv("redis.db", "REDIS_DB")
	_ = vp.BindEnv("app.base_path", "APP_BASE_PATH")
}
