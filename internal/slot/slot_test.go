package slot

import "testing"

func TestPick(t *testing.T) {
	two := []Candidate{{"a/x", 2}, {"b", 2}}
	cases := []struct {
		name      string
		leastBusy bool
		want      []int // picks made without releasing
	}{
		{"first free", false, []int{0, 0, 1, 1, -1}},
		{"least busy", true, []int{0, 1, 0, 1, -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var releases []func()
			for n, want := range tc.want {
				got, release, err := Pick(dir, two, tc.leastBusy)
				if err != nil || got != want {
					t.Fatalf("pick %d = %d, %v; want %d", n, got, err, want)
				}
				if release != nil {
					releases = append(releases, release)
				}
			}
			releases[0]()
			got, release, err := Pick(dir, two, tc.leastBusy)
			if err != nil || got != 0 {
				t.Fatalf("after release = %d, %v", got, err)
			}
			release()
			for _, r := range releases[1:] {
				r()
			}
		})
	}
}

func TestPickZeroMaxMeansOne(t *testing.T) {
	dir := t.TempDir()
	one := []Candidate{{Name: "a"}}
	_, release, err := Pick(dir, one, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if got, _, _ := Pick(dir, one, false); got != -1 {
		t.Fatalf("second pick = %d", got)
	}
}
