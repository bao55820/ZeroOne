package setting

import (
	"log"
	"testing"
)

func TestInit(t *testing.T) {
	if err := Init(); err != nil {
		t.Errorf("Init failed: %v", err) //pass
	}
	log.Printf("MySQLSetting: %v", MySQLSetting.Host) //pass
}
