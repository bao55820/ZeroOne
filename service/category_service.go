package service

import (
	"zeroone/model"

	"gorm.io/gorm"
)

// CategoryService 结构体
type CategoryService struct {
	db *gorm.DB
}

func NewCategoryService(db *gorm.DB) *CategoryService {
	return &CategoryService{db: db}
}

// GetCategoryList 获取列表
func (s *CategoryService) GetCategoryList(page, pageSize int, keyword string) ([]model.Category, int64, error) {
	var categories []model.Category
	var total int64

	tx := s.db.Model(&model.Category{})
	if keyword != "" {
		tx = tx.Where("name LIKE ?", "%"+keyword+"%")
	}
	tx.Count(&total)

	err := tx.Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&categories).Error

	return categories, total, err
}

// GetAll 获取所有
func (s *CategoryService) GetAll() ([]model.Category, error) {
	var categories []model.Category
	err := s.db.Find(&categories).Error
	return categories, err
}

// AddCategory 新增
func (s *CategoryService) AddCategory(name string, parentID uint, desc string) error {
	cat := &model.Category{Name: name, ParentID: categoryParentIDPtr(parentID), Desc: desc}
	return s.db.Transaction(func(tx *gorm.DB) error {
		return tx.Create(cat).Error
	})
}

// UpdateCategory 更新
func (s *CategoryService) UpdateCategory(id uint, name string, parentID uint, desc string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		return tx.Model(&model.Category{}).Where("id = ?", id).Updates(map[string]interface{}{
			"name": name, "parent_id": categoryParentIDPtr(parentID), "desc": desc,
		}).Error
	})
}

// RemoveCategory 删除
func (s *CategoryService) RemoveCategory(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.Category{}, id).Error; err != nil {
			return err
		}
		return tx.Where("parent_id = ?", id).Delete(&model.Category{}).Error
	})
}

func categoryParentIDPtr(parentID uint) *uint {
	if parentID == 0 {
		return nil
	}
	return &parentID
}
