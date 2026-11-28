package admin

import (
	"testing"

	"zeroone/pkg/testutil"
)

func TestPurgeRecycledArticlesPreservesLiveArticlesAndSharedTags(t *testing.T) {
	conn := testutil.AdminDB(t)
	for _, query := range []string{
		`CREATE TEMPORARY TABLE articles (id BIGINT UNSIGNED PRIMARY KEY, deleted_at DATETIME(3)) ENGINE=InnoDB`,
		`CREATE TEMPORARY TABLE tags (id BIGINT UNSIGNED PRIMARY KEY, name VARCHAR(50), sort INT) ENGINE=InnoDB`,
		`CREATE TEMPORARY TABLE article_tags (article_id BIGINT UNSIGNED, tag_id BIGINT UNSIGNED, PRIMARY KEY (article_id, tag_id)) ENGINE=InnoDB`,
		`INSERT INTO articles VALUES (1, NULL), (2, NOW()), (3, NOW())`,
		`INSERT INTO tags VALUES (1, 'shared', 1), (2, 'old', 2), (3, 'other', 0)`,
		`INSERT INTO article_tags VALUES (1,1), (2,1), (2,2), (3,3)`,
	} {
		if err := conn.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	tags, err := loadArticleTagsByID(conn, []uint{1, 2})
	if err != nil || len(tags[1]) != 1 || len(tags[2]) != 2 || tags[2][0].ID != 2 || tags[2][0].Name != "old" {
		t.Fatalf("unexpected grouped tags: %v (%v)", tags, err)
	}
	if err := purgeRecycledArticles(conn, []uint{1, 2}); err != nil {
		t.Fatal(err)
	}
	count := func(query string, expected int64) {
		t.Helper()
		var got int64
		if err := conn.Raw(query).Scan(&got).Error; err != nil || got != expected {
			t.Fatalf("%s: got %d, want %d (%v)", query, got, expected, err)
		}
	}
	count("SELECT COUNT(*) FROM articles WHERE id IN (1,3)", 2)
	count("SELECT COUNT(*) FROM articles WHERE id = 2", 0)
	count("SELECT COUNT(*) FROM tags WHERE id IN (1,3)", 2)
	count("SELECT COUNT(*) FROM tags WHERE id = 2", 0)
	count("SELECT COUNT(*) FROM article_tags WHERE article_id = 1 AND tag_id = 1", 1)
	if err := purgeRecycledArticles(conn, nil); err != nil {
		t.Fatal(err)
	}
	count("SELECT COUNT(*) FROM articles", 1)
	count("SELECT COUNT(*) FROM tags", 1)
	count("SELECT COUNT(*) FROM article_tags", 1)
}
