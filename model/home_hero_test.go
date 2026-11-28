package model

import "testing"

func TestHomeBackgroundNormalizationAndMotion(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{"", true}, {" /upload/images/test.PNG ", true}, {"https://example.com/photo.jpg?v=1", true},
		{"/upload/images/animated.gif", false}, {"/upload/images/../secret.jpg", false},
		{"javascript:alert(1)", false}, {"//example.com/image.png", false}, {"/upload/images/a/b.png", false},
	} {
		updates := map[string]interface{}{"hero_background": tc.raw, "hero_motion": true}
		err := NormalizeHomeAppearance(updates)
		if (err == nil) != tc.valid {
			t.Fatalf("%q: %v", tc.raw, err)
		}
		if err == nil && updates["hero_background"] != "" && updates["hero_motion"] != false {
			t.Fatalf("custom background must disable motion: %v", updates)
		}
	}
	custom := Setting{HeroBackground: "/upload/images/photo.png", HeroMotion: true}
	if custom.HomeMotionEnabled() || custom.HomeBackgroundImage() != "/upload/images/photo.png" {
		t.Fatal("legacy custom image animated")
	}
	if !(Setting{HeroMotion: true}).HomeMotionEnabled() {
		t.Fatal("default motion disabled")
	}
	updates := map[string]interface{}{"site_title": "Blog"}
	if err := NormalizeHomeAppearance(updates); err != nil || len(updates) != 1 {
		t.Fatal("unrelated settings modified")
	}
}
