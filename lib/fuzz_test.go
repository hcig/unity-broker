package lib

import "testing"

func FuzzSet(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 1, 2, 3})
	f.Add([]byte{0, 200, 1, 200, 2, 200})

	f.Fuzz(func(t *testing.T, data []byte) {
		s := NewSet[int]()
		ref := make(map[int]bool)
		for i := 0; i+1 < len(data); i += 2 {
			value := int(int8(data[i+1]))
			switch data[i] % 3 {
			case 0:
				s.Add(value)
				ref[value] = true
			case 1:
				s.Del(value)
				delete(ref, value)
			case 2:
				if s.Has(value) != ref[value] {
					t.Fatalf("Has(%d) = %v, want %v", value, s.Has(value), ref[value])
				}
			}
		}
		for value := range ref {
			if !s.Has(value) {
				t.Fatalf("set lost %d", value)
			}
		}
		high, low := s.Highest(), s.Lowest()
		if len(ref) == 0 {
			if high != nil || low != nil {
				t.Fatalf("empty set returned extremes %v/%v", high, low)
			}
			return
		}
		if high == nil || low == nil {
			t.Fatal("non-empty set returned nil extremes")
		}
		if *high < *low {
			t.Fatalf("Highest %d < Lowest %d", *high, *low)
		}
		for value := range ref {
			if value > *high || value < *low {
				t.Fatalf("extreme bounds do not contain %d (high=%d low=%d)", value, *high, *low)
			}
		}
	})
}

func FuzzCoalesce(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 7, 3})
	f.Add([]byte{0, 0})

	f.Fuzz(func(t *testing.T, data []byte) {
		ints := make([]int, len(data))
		strings := make([]string, len(data))
		pointers := make([]*int, len(data))
		for i, b := range data {
			ints[i] = int(int8(b))
			if b != 0 {
				strings[i] = string([]byte{b})
			}
			if b%2 == 0 {
				value := int(b)
				pointers[i] = &value
			}
		}

		wantInt := 0
		for _, v := range ints {
			if v != 0 {
				wantInt = v
				break
			}
		}
		if got := Coalesce(ints...); got != wantInt {
			t.Fatalf("Coalesce(ints) = %d, want %d", got, wantInt)
		}

		wantString := ""
		for _, v := range strings {
			if v != "" {
				wantString = v
				break
			}
		}
		if got := Coalesce(strings...); got != wantString {
			t.Fatalf("Coalesce(strings) = %q, want %q", got, wantString)
		}
		if got := CoalesceString(strings...); got != wantString {
			t.Fatalf("CoalesceString = %q, want %q", got, wantString)
		}

		var wantPtr *int
		for _, v := range pointers {
			if v != nil {
				wantPtr = v
				break
			}
		}
		if got := Coalesce(pointers...); got != wantPtr {
			t.Fatalf("Coalesce(pointers) = %v, want %v", got, wantPtr)
		}
	})
}
