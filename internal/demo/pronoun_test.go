package demo

import (
	"reflect"
	"regexp"
	"testing"
)

// genderedEN: English gendered pronouns. chiron does not guess a member's
// gender in English output (principles), so the example team — the first
// thing a new user and the model see — names people or says "they".
var genderedEN = regexp.MustCompile(`(?i)\b(he|she|him|her|his|hers|himself|herself)\b`)

// eachString calls f with every string reachable from v (struct fields, slices, maps).
func eachString(v reflect.Value, path string, f func(path, s string)) {
	switch v.Kind() {
	case reflect.String:
		f(path, v.String())
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			eachString(v.Field(i), path+"."+v.Type().Field(i).Name, f)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			eachString(v.Index(i), path, f)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			eachString(v.MapIndex(k), path, f)
		}
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			eachString(v.Elem(), path, f)
		}
	}
}

func TestSeedEnglishTeamHasNoGenderedPronouns(t *testing.T) {
	n := 0
	eachString(reflect.ValueOf(datasetEN), "datasetEN", func(path, s string) {
		n++
		if m := genderedEN.FindString(s); m != "" {
			t.Errorf("%s: %q in %q", path, m, s)
		}
	})
	if n < 100 {
		t.Fatalf("walked only %d strings — the walk is not reaching the dataset", n)
	}
}
