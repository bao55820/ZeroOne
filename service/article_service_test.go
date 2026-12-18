package service

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"zeroone/model"
	setting "zeroone/pkg/settings"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 使用独立连接上的 InnoDB 临时表，验证真实 MySQL 事务，不修改配置库中的业务表。
func articleTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	if err := setting.Init(); err != nil {
		t.Fatal(err)
	}
	cfg := mysqlDriver.NewConfig()
	cfg.User = setting.MySQLSetting.User
	cfg.Passwd = setting.MySQLSetting.Password
	cfg.Net = "tcp"
	cfg.Addr = fmt.Sprintf("%s:%d", setting.MySQLSetting.Host, setting.MySQLSetting.Port)
	cfg.DBName = setting.MySQLSetting.DBName
	cfg.ParseTime = true
	sqlDB, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	conn, err := sqlDB.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	testDB, err := gorm.Open(mysql.New(mysql.Config{
		Conn: conn, SkipInitializeWithVersion: true,
	}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	for _, ddl := range []string{
		`CREATE TEMPORARY TABLE articles (
			id bigint unsigned AUTO_INCREMENT PRIMARY KEY,
			created_at datetime(3), updated_at datetime(3), deleted_at datetime(3),
			title varchar(100) NOT NULL, slug varchar(100) NOT NULL DEFAULT '',
			cid bigint unsigned NOT NULL, ` + "`desc`" + ` varchar(200), content longtext,
			img varchar(2048), is_pinned boolean NOT NULL DEFAULT 0, home_pin_rank BIGINT NOT NULL DEFAULT 0, comment_count int DEFAULT 0, read_count int DEFAULT 0,
			view_count int DEFAULT 0,
			status int DEFAULT 0, weight int DEFAULT 0, published_at datetime(3),
			author varchar(100), UNIQUE KEY (slug)
		) ENGINE=InnoDB`,
		`CREATE TEMPORARY TABLE tags (
			id bigint unsigned AUTO_INCREMENT PRIMARY KEY,
			created_at datetime(3), updated_at datetime(3), deleted_at datetime(3),
			name varchar(50) NOT NULL, category_id bigint unsigned NOT NULL DEFAULT 0,
			sort int DEFAULT 0, UNIQUE KEY (category_id, name)
		) ENGINE=InnoDB`,
		`CREATE TEMPORARY TABLE article_tags (
			article_id bigint unsigned NOT NULL, tag_id bigint unsigned NOT NULL,
			PRIMARY KEY (article_id, tag_id)
		) ENGINE=InnoDB`,
		`CREATE TEMPORARY TABLE categories (
			id bigint unsigned PRIMARY KEY, name varchar(50), deleted_at datetime(3)
		) ENGINE=InnoDB`,
		`CREATE TEMPORARY TABLE home_pin_states (id bigint unsigned PRIMARY KEY) ENGINE=InnoDB`,
		`INSERT INTO home_pin_states VALUES (1)`,
	} {
		if err := testDB.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := testDB.Exec("INSERT INTO categories (id, name) VALUES (1, 'test')").Error; err != nil {
		t.Fatal(err)
	}
	return testDB
}

func articleTagIDs(t *testing.T, testDB *gorm.DB, articleID uint) []uint {
	t.Helper()
	var ids []uint
	if err := testDB.Table("article_tags").Where("article_id = ?", articleID).
		Order("tag_id").Pluck("tag_id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestIncrementViewPreservesArticleUpdateTime(t *testing.T) {
	database := articleTestDB(t)
	article := model.Article{Title: "阅读统计", Slug: "view-counter", Cid: 1}
	if err := database.Create(&article).Error; err != nil {
		t.Fatal(err)
	}
	NewArticleService(database).IncrementView(article.ID)
	var stored model.Article
	if err := database.First(&stored, article.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.ReadCount != 1 || stored.ViewCount != 1 || !stored.UpdatedAt.Equal(article.UpdatedAt) {
		t.Fatalf("reading changed content timestamp or counters: %+v", stored)
	}
}

func TestArticleSaveCommitsStatusAndTags(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
	}{
		{name: "draft", status: 0},
		{name: "published", status: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testDB := articleTestDB(t)
			svc := NewArticleService(testDB)
			global := model.Tag{Name: "global", CategoryID: 0}
			sharedGlobal := model.Tag{Name: "shared", CategoryID: 0}
			local := model.Tag{Name: "shared", CategoryID: 1}
			for _, tag := range []*model.Tag{&global, &sharedGlobal, &local} {
				if err := testDB.Create(tag).Error; err != nil {
					t.Fatal(err)
				}
			}
			article := model.Article{Title: tc.name, Cid: 1, Status: tc.status, Img: "/upload/images/original-cover.png", IsPinned: true}
			if err := svc.CreateArticle(&article, []string{"global", "shared", "new", "new"}); err != nil {
				t.Fatal(err)
			}
			var stored model.Article
			if err := testDB.First(&stored, article.ID).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Status != tc.status || stored.Slug == "" {
				t.Fatalf("unexpected article: status=%d slug=%q", stored.Status, stored.Slug)
			}
			if (stored.PublishedAt != nil) != (tc.status == 1) {
				t.Fatalf("unexpected published_at: %v", stored.PublishedAt)
			}
			if !stored.IsPinned || stored.Img != article.Img {
				t.Fatal("cover and pin not persisted on creation")
			}
			_, detailErr := svc.GetArticleBySlug(stored.Slug)
			if tc.status == 0 && !errors.Is(detailErr, gorm.ErrRecordNotFound) {
				t.Fatalf("draft must not be publicly accessible: %v", detailErr)
			}
			if tc.status == 1 && detailErr != nil {
				t.Fatal(detailErr)
			}
			publicArticles, total, err := svc.GetArticles(1, 10, "", "", 1)
			if err != nil {
				t.Fatal(err)
			}
			if total != int64(tc.status) || len(publicArticles) != tc.status {
				t.Fatalf("unexpected published list: count=%d total=%d", len(publicArticles), total)
			}
			ids := articleTagIDs(t, testDB, article.ID)
			var created model.Tag
			if err := testDB.Where("name = ? AND category_id = ?", "new", 1).First(&created).Error; err != nil {
				t.Fatal(err)
			}
			wantIDs := []uint{global.ID, local.ID, created.ID}
			if !slices.Equal(ids, wantIDs) {
				t.Fatalf("tag reuse/deduplication: got %v want %v", ids, wantIDs)
			}

			// 编辑保留原发布状态，并将标签替换为新的选择。
			article.Title = "updated"
			article.Img = ""
			article.IsPinned = false
			if err := svc.UpdateArticle(&article, []string{"replacement"}); err != nil {
				t.Fatal(err)
			}
			var updated model.Article
			if err := testDB.First(&updated, article.ID).Error; err != nil {
				t.Fatal(err)
			}
			if updated.Title != "updated" || updated.Status != tc.status {
				t.Fatalf("unexpected updated article: %s status=%d", updated.Title, updated.Status)
			}
			if updated.IsPinned || updated.Img != "" {
				t.Fatal("cover removal and unpin not persisted")
			}
			if tc.status == 1 && !updated.PublishedAt.Equal(*stored.PublishedAt) {
				t.Fatal("presentation edit changed publication time")
			}
			var replacement model.Tag
			if err := testDB.Where("name = ? AND category_id = ?", "replacement", 1).First(&replacement).Error; err != nil {
				t.Fatal(err)
			}
			if ids := articleTagIDs(t, testDB, article.ID); !slices.Equal(ids, []uint{replacement.ID}) {
				t.Fatalf("tags were not replaced: %v", ids)
			}
			// 空标签列表应清除全部关联。
			if err := svc.UpdateArticle(&article, nil); err != nil {
				t.Fatal(err)
			}
			if ids := articleTagIDs(t, testDB, article.ID); len(ids) != 0 {
				t.Fatalf("tags were not cleared: %v", ids)
			}
		})
	}
}

func TestArticleSaveRollsBackOnTagFailure(t *testing.T) {
	for _, operation := range []string{"create", "update"} {
		for _, stage := range []string{"tag_create", "association"} {
			t.Run(operation+"/"+stage, func(t *testing.T) {
				testDB := articleTestDB(t)
				svc := NewArticleService(testDB)
				article := model.Article{Title: "new article", Cid: 1, Status: 0}
				var original model.Article
				var originalTagIDs []uint
				if operation == "update" {
					article.Title = "original"
					if err := svc.CreateArticle(&article, []string{"original tag"}); err != nil {
						t.Fatal(err)
					}
					if err := testDB.First(&original, article.ID).Error; err != nil {
						t.Fatal(err)
					}
					originalTagIDs = articleTagIDs(t, testDB, article.ID)
					article.Title = "changed"
					article.Content = "changed content"
					article.Slug = "changed-slug"
					article.IsPinned = true
				}
				injectedErr := errors.New("injected tag save failure")
				// 第二个标签失败：验证第一个已写入的标签及关联也会回滚。
				if stage == "tag_create" {
					err := testDB.Callback().Create().Before("gorm:create").Register("test:tag_failure", func(tx *gorm.DB) {
						if tag, ok := tx.Statement.Dest.(*model.Tag); ok && tag.Name == "fail" {
							tx.AddError(injectedErr)
						}
					})
					if err != nil {
						t.Fatal(err)
					}
				} else {
					insertCount := 0
					err := testDB.Callback().Raw().Before("gorm:raw").Register("test:association_failure", func(tx *gorm.DB) {
						if strings.HasPrefix(tx.Statement.SQL.String(), "INSERT INTO article_tags") {
							insertCount++
							if insertCount == 2 {
								tx.AddError(injectedErr)
							}
						}
					})
					if err != nil {
						t.Fatal(err)
					}
				}
				var err error
				if operation == "create" {
					err = svc.CreateArticle(&article, []string{"staged", "fail"})
				} else {
					err = svc.UpdateArticle(&article, []string{"staged", "fail"})
				}
				if !errors.Is(err, injectedErr) {
					t.Fatalf("expected injected failure, got %v", err)
				}
				var count int64
				if err := testDB.Model(&model.Tag{}).Where("name IN ?", []string{"staged", "fail"}).
					Count(&count).Error; err != nil {
					t.Fatal(err)
				}
				if count != 0 {
					t.Fatalf("new tags survived rollback: %d", count)
				}
				if operation == "create" {
					if err := testDB.Model(&model.Article{}).Count(&count).Error; err != nil {
						t.Fatal(err)
					}
					if count != 0 {
						t.Fatalf("new article survived rollback: %d", count)
					}
					if ids := articleTagIDs(t, testDB, article.ID); len(ids) != 0 {
						t.Fatalf("new associations survived rollback: %v", ids)
					}
				} else {
					var restored model.Article
					if err := testDB.First(&restored, article.ID).Error; err != nil {
						t.Fatal(err)
					}
					if restored.Title != original.Title || restored.Content != original.Content ||
						restored.Slug != original.Slug || restored.Status != original.Status ||
						!restored.UpdatedAt.Equal(original.UpdatedAt) {
						t.Fatalf("article changes survived rollback: %+v", restored)
					}
					if ids := articleTagIDs(t, testDB, article.ID); !slices.Equal(ids, originalTagIDs) {
						t.Fatalf("original associations were not restored: %v", ids)
					}
				}
			})
		}
	}
}
