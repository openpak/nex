package api

import "testing"

func TestCourseCodeRoundTripAndCheck(t *testing.T) {
	t.Setenv("SMM_COURSE_CODE_KEY", "00000001")
	got := CourseCode(0x3D1D4F)
	id, ok := ParseCourseCode(got)
	if !ok || id != 0x3D1D4F {
		t.Fatalf("round trip %s -> %d %v", got, id, ok)
	}
	if _, ok := ParseCourseCode("FFFF-0000-003D-1D4F"); ok && got != "FFFF-0000-003D-1D4F" {
		t.Fatal("wrong checksum parsed")
	}
}

func TestParseCourseCodeForms(t *testing.T) {
	t.Setenv("SMM_COURSE_CODE_KEY", "00000001")
	code := CourseCode(943270)
	if id, ok := ParseCourseCode("943270"); !ok || id != 943270 {
		t.Errorf("decimal: %d %v", id, ok)
	}
	if id, ok := ParseCourseCode(code[:4] + code[5:9] + code[10:14] + code[15:]); !ok || id != 943270 {
		t.Errorf("no dashes: %d %v", id, ok)
	}
	for _, bad := range []string{"", "0", "abc", "0000-0000-000E", "99999999999999999999"} {
		if _, ok := ParseCourseCode(bad); ok {
			t.Errorf("%q must not parse", bad)
		}
	}
	badChar := "0"
	if code[0] == '0' {
		badChar = "1"
	}
	if _, ok := ParseCourseCode(badChar + code[1:]); ok {
		t.Errorf("tampered checksum must not parse")
	}
}
