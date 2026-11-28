package service

import (
	"errors"
	"strings"
	"unicode/utf8"
	"zeroone/model"
	logger "zeroone/pkg/logger"
	"zeroone/pkg/util"
	"zeroone/utils"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// AdminService 结构体
type AdminService struct {
	db *gorm.DB
}

// NewAdminService 构造函数 (直接接收 *gorm.DB)
func NewAdminService(db *gorm.DB) *AdminService {
	return &AdminService{db: db}
}

// EmailLoginEnabled 只读取单管理员的登录方式，不向公开页面返回邮箱地址。
func (s *AdminService) EmailLoginEnabled() bool {
	var admin model.Admin
	if err := s.db.Select("id", "email").Order("id ASC").First(&admin).Error; err != nil {
		return false
	}
	return admin.HasEmail()
}

func (s *AdminService) Login(req model.LoginReq) (string, error) {
	var admin model.Admin
	// 直接使用 GORM 查询
	account := strings.TrimSpace(req.Username)
	query := s.db.Where("username = ? AND (email IS NULL OR email = '')", account)
	if strings.Contains(account, "@") {
		email, err := NormalizeEmail(account)
		if err != nil {
			return "", errors.New("账号或密码错误")
		}
		query = s.db.Where("email = ?", email)
	}
	if err := query.First(&admin).Error; err != nil {
		return "", errors.New("账号或密码错误")
	}

	logger.Operationf("后台登录尝试 username=%s", req.Username)

	// 验证密码
	err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(req.Password))
	if err != nil || admin.Status != 1 {
		logger.Operationf("后台登录失败 username=%s reason=invalid_credentials", req.Username)
		return "", errors.New("账号或密码错误")
	}

	// 生成 Token
	token, err := util.GenerateTokenWithVersion(admin.ID, admin.Username, admin.SessionVersion)
	if err != nil {
		logger.Errorf("后台登录生成 token 失败 username=%s err=%v", req.Username, err)
		return "", errors.New("生成令牌失败")
	}
	logger.Operationf("后台登录成功 username=%s", req.Username)
	return token, nil
}

var ErrAdminSessionExpired = errors.New("账号信息已变更，请重新登录")

// ValidateSession 对照当前账号校验凭证，改名、改密后旧凭证不能再使用。
func (s *AdminService) ValidateSession(claims *util.Claims) (*model.Admin, error) {
	var admin model.Admin
	if claims == nil || claims.UserID == 0 {
		return nil, ErrAdminSessionExpired
	}
	if err := s.db.First(&admin, claims.UserID).Error; err != nil {
		return nil, err
	}
	if admin.Status != 1 || admin.Username != claims.Username || admin.SessionVersion != claims.SessionVersion {
		return nil, ErrAdminSessionExpired
	}
	return &admin, nil
}

func (s *AdminService) ChangePassword(admin *model.Admin, oldPassword, newPassword string) error {
	if !utils.CheckPassword(oldPassword, admin.PasswordHash) {
		return errors.New("当前密码错误")
	}
	if err := ValidateNewPassword(newPassword); err != nil {
		return err
	}
	if utils.CheckPassword(newPassword, admin.PasswordHash) {
		return errors.New("新密码不能与当前密码相同")
	}
	hash := utils.HashPassword(newPassword)
	if hash == "" {
		return errors.New("密码更新失败")
	}
	return s.updateCredentials(admin, map[string]interface{}{"password_hash": hash})
}

func ValidateNewPassword(password string) error {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 12 || len(password) > 72 || strings.TrimSpace(password) == "" {
		return errors.New("新密码至少 12 个字符，最多 72 字节")
	}
	return nil
}

func (s *AdminService) LogoutAll(admin *model.Admin) error {
	return s.updateCredentials(admin, map[string]interface{}{})
}

func (s *AdminService) updateCredentials(admin *model.Admin, changes map[string]interface{}) error {
	changes["session_version"] = gorm.Expr("session_version + 1")
	result := s.db.Model(&model.Admin{}).
		Where("id = ? AND session_version = ? AND status = ?", admin.ID, admin.SessionVersion, 1).
		Updates(changes)
	if result.Error != nil {
		var duplicate *mysqlDriver.MySQLError
		if errors.As(result.Error, &duplicate) && duplicate.Number == 1062 {
			if _, emailChange := changes["email"]; emailChange {
				return errors.New("该邮箱已被绑定")
			}
			return errors.New("该用户名已被使用")
		}
		return errors.New("账号更新失败，请稍后重试")
	}
	if result.RowsAffected != 1 {
		return ErrAdminSessionExpired
	}
	return nil
}
