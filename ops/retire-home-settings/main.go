// Run from the project root with the old application stopped:
// go run ./ops/retire-home-settings          (inventory only)
// go run ./ops/retire-home-settings --apply  (backup and remove obsolete settings)
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zeroone/db"
	setting "zeroone/pkg/settings"
)

var retiredColumns = []string{
	"welcome_title", "welcome_desc",
	"hero_card_kicker", "hero_card_title", "hero_card_desc", "hero_card_tags",
}

func cleanBrandConfig(raw string) (string, error) {
	const startMarker = "<!-- BLOG_EXT_SETTINGS_START -->"
	const endMarker = "<!-- BLOG_EXT_SETTINGS_END -->"
	start, end := strings.Index(raw, startMarker), strings.Index(raw, endMarker)
	if start == -1 && end == -1 {
		return raw, nil
	}
	if start == -1 || end <= start {
		return "", fmt.Errorf("invalid extension settings markers")
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw[start+len(startMarker):end]), &config); err != nil {
		return "", err
	}
	if _, present := config["logo_url"]; !present {
		return raw, nil
	}
	delete(config, "logo_url")
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return "", err
	}
	return raw[:start] + startMarker + "\n" + string(data) + "\n" + raw[end:], nil
}

func run(apply bool) error {
	if err := setting.Init(); err != nil {
		return err
	}
	if err := db.ConnectDB(); err != nil {
		return err
	}
	conn, err := db.DB.DB()
	if err != nil {
		return err
	}
	defer conn.Close()
	var records []map[string]interface{}
	if err := db.DB.Table("settings").Find(&records).Error; err != nil {
		return err
	}
	var columns []string
	for _, col := range retiredColumns {
		if db.DB.Migrator().HasColumn("settings", col) {
			columns = append(columns, col)
		}
	}
	changes := map[interface{}]string{}
	for _, record := range records {
		for key, value := range record {
			if data, ok := value.([]byte); ok {
				record[key] = string(data)
			}
		}
		raw, _ := record["about_content"].(string)
		clean, err := cleanBrandConfig(raw)
		if err != nil {
			return fmt.Errorf("settings extension cleanup failed: %w", err)
		}
		if clean != raw {
			changes[record["id"]] = clean
		}
	}
	fmt.Printf("Inventory: %d retired columns, %d rows with old Logo configuration\n", len(columns), len(changes))
	if !apply || (len(columns) == 0 && len(changes) == 0) {
		fmt.Println("No changes made")
		return nil
	}
	var tableName, schema string
	if err := conn.QueryRow("SHOW CREATE TABLE settings").Scan(&tableName, &schema); err != nil {
		return err
	}
	backupDir := filepath.Join("backups", "retired-home-settings-"+time.Now().Format("20060102-150405.000000000"))
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(backupDir, "rows.json"), data, 0600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(backupDir, "schema.sql"), []byte(schema+";\n"), 0600); err != nil {
		return err
	}
	for id, clean := range changes {
		if err := db.DB.Table("settings").Where("id = ?", id).Update("about_content", clean).Error; err != nil {
			return err
		}
	}
	for _, col := range columns {
		if err := db.DB.Migrator().DropColumn("settings", col); err != nil {
			return err
		}
	}
	fmt.Printf("Removed %d columns and %d old Logo configs; backup: %s\n", len(columns), len(changes), backupDir)
	return nil
}

func main() {
	apply := flag.Bool("apply", false, "back up and remove obsolete home settings")
	flag.Parse()
	if err := run(*apply); err != nil {
		log.Fatal(err)
	}
}
