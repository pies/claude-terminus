package todo

import "testing"

func TestCrossLink(t *testing.T) {
	mrs := []gitlabMR{
		{URL: "https://gitlab.com/shop/api/-/merge_requests/12", Title: "JP2-1231: fill the RSID"},
		{URL: "https://gitlab.com/shop/web/-/merge_requests/7", Title: "Faster search", Branch: "jp2-1240-search"},
		{URL: "https://gitlab.com/shop/web/-/merge_requests/8", Title: "Totals", Branch: "fix-totals"},
	}
	in := `- Search
  - Empty RSID | merged - JP2-1231 ^ab12
  - Faster search | in review - https://gitlab.com/shop/web/-/merge_requests/7 ^cd34
  - Totals | open ^ef56
  + Old one - JP2-1231

- JP2-1231 theme
`
	want := `- Search
  - Empty RSID | merged - JP2-1231 https://gitlab.com/shop/api/-/merge_requests/12 ^ab12
  - Faster search | in review - https://gitlab.com/shop/web/-/merge_requests/7 JP2-1240 ^cd34
  - Totals | open ^ef56
  + Old one - JP2-1231

- JP2-1231 theme
`
	if got := crossLink(in, mrs); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := crossLink("- A\n  - Task one ^aa11\n", mrs); got != "- A\n  - Task one ^aa11\n" {
		t.Error(got)
	}
}
