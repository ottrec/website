package templates

import (
	"testing"

	"github.com/ottrec/website/static"
)

func TestScheduleCategoryIcons(t *testing.T) {
	for _, cat := range ScheduleCategories {
		func() {
			defer func() {
				if x := recover(); x != nil {
					t.Errorf("category %q: %v", cat.Slug, x)
				}
			}()
			static.SVGIcon(cat.SVGIcon)
			static.Icon(cat.Icon)
		}()
	}
}
