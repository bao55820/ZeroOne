package admin

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"zeroone/db"
	"zeroone/model"
	"zeroone/pkg/testutil"

	"github.com/gin-gonic/gin"
)

// Temporary tables shadow the real content tables on an isolated connection.
func TestTaxonomyMutationsAndTree(t *testing.T) {
	testDB := testutil.AdminDB(t)
	for _, table := range []string{"nav_categories", "categories", "articles", "tags"} {
		var ddl struct {
			Table  string
			Create string `gorm:"column:Create Table"`
		}
		if err := testDB.Raw("SHOW CREATE TABLE " + table).Scan(&ddl).Error; err != nil {
			t.Fatal(err)
		}
		statement := strings.Replace(ddl.Create, "CREATE TABLE", "CREATE TEMPORARY TABLE", 1)
		if table == "categories" && !strings.Contains(statement, "`hidden`") {
			statement = strings.Replace(statement, "(\n", "(\n  `hidden` boolean NOT NULL DEFAULT false,\n", 1)
		}
		if table == "articles" && !strings.Contains(statement, "`home_pin_rank`") {
			statement = strings.Replace(statement, "(\n", "(\n  `home_pin_rank` bigint NOT NULL DEFAULT 0,\n", 1)
		}
		// MySQL temporary tables cannot carry foreign keys. Keep all columns
		// and indexes; association protection is exercised through the API.
		var lines []string
		for _, line := range strings.Split(statement, "\n") {
			if !strings.Contains(line, "FOREIGN KEY") {
				lines = append(lines, line)
			}
		}
		statement = strings.Replace(strings.Join(lines, "\n"), ",\n)", "\n)", 1)
		statement = regexp.MustCompile(`AUTO_INCREMENT=\d+`).ReplaceAllString(statement, "AUTO_INCREMENT=1")
		if err := testDB.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	previous := db.DB
	db.DB = testDB
	t.Cleanup(func() { db.DB = previous })
	r := gin.New()
	tree, nav, column := NewTreeController(), NewNavController(), NewCategoryController(nil)
	r.GET("/tree", tree.GetTree)
	r.POST("/nav/create", nav.Create)
	r.PUT("/nav/:id", nav.Update)
	r.DELETE("/nav/:id", nav.Delete)
	r.POST("/column/create", column.Create)
	r.PUT("/column/:id", column.Update)
	r.PUT("/column/:id/visibility", column.UpdateVisibility)
	r.DELETE("/column/:id", column.Delete)
	r.POST("/column/batch", column.BatchDelete)
	call := func(method, path, body string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		var result map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err, rec.Body.String())
		}
		return result
	}
	expect := func(method, path, body string, success bool) {
		t.Helper()
		result := call(method, path, body)
		if (result["code"] == float64(200)) != success {
			t.Fatalf("%s %s: %v", method, path, result)
		}
	}
	expect("POST", "/nav/create", `{"name":"隐藏分类","show":false}`, true)
	expect("POST", "/nav/create", `{"name":"显示分类","show":true}`, true)
	var groups []model.NavCategory
	testDB.Order("id asc").Find(&groups)
	if len(groups) != 2 || groups[0].Show || !groups[1].Show {
		t.Fatal("explicit visibility was not saved", groups)
	}
	expect("POST", "/column/create", `{"name":"专栏一","classification_id":1,"nav_id":2,"desc":"简介"}`, true)
	expect("POST", "/column/create", `{"name":"专栏二","nav_id":1}`, true)
	expect("POST", "/column/create", `{"name":"无效归属","classification_id":999}`, false)
	expect("POST", "/column/create", `{"name":"空专栏","classification_id":0}`, true)
	var col model.Category
	testDB.First(&col, 1)
	if col.NavID != 1 || col.Desc != "简介" || col.Hidden {
		t.Fatal("semantic field did not take precedence", col)
	}
	article := model.Article{Title: "文章", Slug: "taxonomy-test", Cid: 1}
	if err := testDB.Create(&article).Error; err != nil {
		t.Fatal(err)
	}
	tag := model.Tag{Name: "标签", CategoryID: 1}
	if err := testDB.Create(&tag).Error; err != nil {
		t.Fatal(err)
	}
	expect("DELETE", "/column/1", "", false)
	expect("POST", "/column/batch", `{"ids":[1,3]}`, false)
	expect("POST", "/column/batch", `{"ids":[]}`, false)
	expect("DELETE", "/nav/1", "", false)
	expect("PUT", "/column/1/visibility", `{}`, false)
	expect("PUT", "/column/999/visibility", `{"show":false}`, false)
	expect("PUT", "/column/1/visibility", `{"show":false}`, true)
	expect("PUT", "/column/1", `{"name":"新名称","classification_id":2,"desc":"新简介","sort":5}`, true)
	testDB.First(&col, 1)
	testDB.First(&article, article.ID)
	testDB.First(&tag, tag.ID)
	if col.NavID != 2 || col.Desc != "新简介" || !col.Hidden || article.Cid != 1 || tag.CategoryID != 1 {
		t.Fatal("transfer changed article or tag membership")
	}
	// An orphan must remain visible in the unclassified group.
	if err := testDB.Model(&model.Category{}).Where("id = 3").Update("nav_id", 999).Error; err != nil {
		t.Fatal(err)
	}
	result := call("GET", "/tree", "")
	data := result["data"].(map[string]any)
	if !reflect.DeepEqual(data["categoryGroups"], data["navs"]) {
		t.Fatal("legacy alias differs")
	}
	moved := data["categoryGroups"].([]any)[1].(map[string]any)["columns"].([]any)[0].(map[string]any)
	if moved["id"] != float64(1) || moved["show"] != false {
		t.Fatal("hidden column should appear in admin with its switch off", moved)
	}
	expect("PUT", "/column/1/visibility", `{"show":true}`, true)
	loose := data["unclassifiedColumns"].([]any)
	if len(loose) != 1 || loose[0].(map[string]any)["orphaned"] != true {
		t.Fatal("orphan omitted", loose)
	}
	// Empty columns retain their tags as global tags after removal.
	emptyTag := model.Tag{Name: "空专栏标签", CategoryID: 3}
	if err := testDB.Create(&emptyTag).Error; err != nil {
		t.Fatal(err)
	}
	expect("DELETE", "/column/3", "", true)
	testDB.First(&emptyTag, emptyTag.ID)
	if emptyTag.CategoryID != 0 {
		t.Fatal("tag was not preserved")
	}
	expect("PUT", "/nav/1", `{"name":"隐藏分类","show":false,"sort":9999}`, true)
	result = call("GET", "/tree", "")
	nodes := result["data"].(map[string]any)["categoryGroups"].([]any)
	if nodes[0].(map[string]any)["id"] != float64(1) || nodes[1].(map[string]any)["id"] != float64(2) {
		t.Fatal("categories should use creation order")
	}
	testDB.First(&col, 1)
	if col.Sort != 0 || col.Hidden {
		t.Fatal("retired sort field was accepted")
	}
	// A freshly created empty category can be deleted immediately by its ID.
	created := call("POST", "/nav/create", `{"name":"可删除空分类","show":true}`)
	if created["code"] != float64(200) || created["data"].(map[string]any)["id"] != float64(3) {
		t.Fatal("creation did not identify the new category", created)
	}
	expect("DELETE", "/nav/3", "", true)
	var remaining int64
	testDB.Model(&model.NavCategory{}).Where("id = 3").Count(&remaining)
	if remaining != 0 {
		t.Fatal("new empty category was not deleted")
	}
	expect("DELETE", "/nav/3", "", false)
	expect("DELETE", "/nav/0", "", false)
	expect("DELETE", "/nav/invalid", "", false)
	expect("DELETE", "/nav/99999", "", false)
}
