package service

import (
	"errors"
	"slices"
	"testing"
	"zeroone/model"
)

func TestHomePinOrderLifecycle(t *testing.T) {
	db := articleTestDB(t)
	if err := db.Exec(`INSERT INTO articles (id, slug, title, cid, status, is_pinned, weight, created_at, updated_at)
		VALUES (1,'a','A',1,1,1,10,'2026-01-01','2026-01-01'),
		       (2,'b','B',1,1,1,20,'2026-01-01','2026-01-01'),
		       (3,'c','C',1,1,0,99,'2026-01-01','2026-01-01'),
		       (4,'d','D',1,0,1,999,'2026-01-01','2026-01-01'),
		       (5,'e','E',1,1,1,0,'2026-01-01','2026-01-01')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&model.Article{}, 5).Error; err != nil {
		t.Fatal(err)
	}
	assertOrder := func(want ...uint) {
		t.Helper()
		pins, err := ListHomePins(db)
		var adminIDs []uint
		for _, pin := range pins {
			adminIDs = append(adminIDs, pin.ID)
		}
		if err != nil || !slices.Equal(adminIDs, want) {
			t.Fatalf("admin order=%v, want %v (%v)", adminIDs, want, err)
		}
		var homeIDs []uint
		err = db.Model(&model.Article{}).Where("status = 1").Order(model.HomePinOrder).Limit(len(want)).Pluck("id", &homeIDs).Error
		if err != nil || !slices.Equal(homeIDs, want) {
			t.Fatalf("home order=%v, want %v (%v)", homeIDs, want, err)
		}
	}
	if err := InitHomePinOrder(db); err != nil {
		t.Fatal(err)
	}
	assertOrder(2, 1)
	if err := SetHomePin(db, 3, true); err != nil {
		t.Fatal(err)
	}
	assertOrder(2, 1, 3)
	if _, err := MoveHomePin(db, 3, 2, -1); !errors.Is(err, ErrHomePinConflict) {
		t.Fatalf("expected stale neighbor conflict, got %v", err)
	}
	if _, err := MoveHomePin(db, 3, 1, -1); err != nil {
		t.Fatal(err)
	}
	assertOrder(2, 3, 1)
	var article model.Article
	if err := db.First(&article, 3).Error; err != nil {
		t.Fatal(err)
	}
	if article.Weight != 99 || article.UpdatedAt.Day() != 1 || article.UpdatedAt.Month() != 1 {
		t.Fatalf("the swap modified unrelated article fields: weight=%d updated_at=%v", article.Weight, article.UpdatedAt)
	}
	article.Weight = 123
	if err := NewArticleService(db).UpdateArticle(&article, nil); err != nil {
		t.Fatal(err)
	}
	if err := InitHomePinOrder(db); err != nil {
		t.Fatal(err)
	}
	assertOrder(2, 3, 1)
	if n, err := SetArticlePublication(db, []int{2}, false); err != nil || n != 1 {
		t.Fatalf("withdraw: affected=%d, err=%v", n, err)
	}
	assertOrder(3, 1)
	if err := SetHomePin(db, 2, true); !errors.Is(err, ErrHomePinDraft) {
		t.Fatalf("draft accepted as a pin: %v", err)
	}
	if n, err := SetArticlePublication(db, []int{2, 4}, true); err != nil || n != 2 {
		t.Fatalf("republish: affected=%d, err=%v", n, err)
	}
	assertOrder(3, 1, 4)
	if err := SetHomePin(db, 2, true); err != nil {
		t.Fatal(err)
	}
	if err := SetHomePin(db, 1, false); err != nil {
		t.Fatal(err)
	}
	if err := SetHomePin(db, 1, true); err != nil {
		t.Fatal(err)
	}
	assertOrder(3, 4, 2, 1)
	created := model.Article{Title: "Pinned on publish", Cid: 1, Status: 1, IsPinned: true, Weight: 9999}
	if err := NewArticleService(db).CreateArticle(&created, nil); err != nil {
		t.Fatal(err)
	}
	assertOrder(3, 4, 2, 1, created.ID)
}
