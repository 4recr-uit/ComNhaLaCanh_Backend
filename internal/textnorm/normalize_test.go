package textnorm

import (
	"reflect"
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "   ", want: ""},
		{name: "vietnamese phrase", in: "  Đậu Hũ Sốt Cà Chua  ", want: "dau hu sot ca chua"},
		{name: "uppercase D stroke", in: "ĐƯỜNG TRẮNG", want: "duong trang"},
		{name: "pork belly", in: "Thịt Ba Chỉ   (Heo)", want: "thit ba chi (heo)"},
		{name: "dau phu", in: "đậu phụ", want: "dau phu"},
		{name: "nuoc mam", in: "Nước   mắm  ngon", want: "nuoc mam ngon"},
		{name: "rau muong", in: "Rau Muống Xào Tỏi", want: "rau muong xao toi"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Normalize(tc.in)
			if got != tc.want {
				t.Fatalf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestTokenizeAndContainsAllTerms(t *testing.T) {
	terms := Tokenize("  tỏi   rau muống ")
	want := []string{"toi", "rau", "muong"}
	if !reflect.DeepEqual(terms, want) {
		t.Fatalf("Tokenize() = %v, want %v", terms, want)
	}

	target := Normalize("Rau muống xào tỏi · Tỏi ta")
	if !ContainsAllTerms(target, terms) {
		t.Fatalf("expected %q to contain all terms %v", target, terms)
	}
	if ContainsAllTerms(target, []string{"toi", "tom"}) {
		t.Fatalf("did not expect %q to contain 'tom'", target)
	}
}
