/*
 * Warp (C) 2019-2020 MinIO, Inc.
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program.  If not, see <http://www.gnu.org/licenses/>.
 */

package generator

import (
	"fmt"
	"io"
	"math/rand"
	"strings"
	"testing"
)

func TestNew(t *testing.T) {
	type args struct {
		opts []Option
	}
	tests := []struct {
		name     string
		args     args
		wantErr  bool
		wantSize int
	}{
		{
			name: "Default",
			args: args{
				opts: nil,
			},
			wantErr:  false,
			wantSize: 1 << 20,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := New(tt.args.opts...)
			if (err != nil) != tt.wantErr {
				t.Errorf("New() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			if got == nil {
				t.Errorf("New() got = nil, want not nil")
				return
			}
			obj := got.Object()
			b, err := io.ReadAll(obj.Reader)
			if err != nil {
				t.Error(err)
				return
			}
			if len(b) != tt.wantSize {
				t.Errorf("New() size = %v, wantSize = %v", len(b), tt.wantSize)
				return
			}
			n, err := obj.Reader.Seek(0, 0)
			if err != nil {
				t.Error(err)
				return
			}
			if n != 0 {
				t.Errorf("Expected 0, got %v", n)
				return
			}
			b, err = io.ReadAll(obj.Reader)
			if err != nil {
				t.Error(err)
				return
			}
			if len(b) != tt.wantSize {
				t.Errorf("New() size = %v, wantSize = %v", len(b), tt.wantSize)
				return
			}
			n, err = obj.Reader.Seek(10, 0)
			if err != nil {
				t.Error(err)
				return
			}
			if n != 10 {
				t.Errorf("Expected 10, got %v", n)
				return
			}
			b, err = io.ReadAll(obj.Reader)
			if err != nil {
				return
			}
			if len(b) != tt.wantSize-10 {
				t.Errorf("New() size = %v, wantSize = %v", len(b), tt.wantSize)
				return
			}
			n, err = obj.Reader.Seek(10, io.SeekCurrent)
			if err != io.ErrUnexpectedEOF {
				t.Errorf("Expected io.ErrUnexpectedEOF, got %v", err)
				return
			}
			if n != 0 {
				t.Errorf("Expected 0, got %v", n)
				return
			}
		})
	}
}

func BenchmarkWithRandomData(b *testing.B) {
	type args struct {
		opts []Option
	}
	tests := []struct {
		name string
		args args
	}{
		{
			name: "64KiB",
			args: args{opts: []Option{WithSize(1 << 16), WithRandomData().Apply()}},
		},
		{
			name: "1MiB",
			args: args{opts: []Option{WithSize(1 << 20), WithRandomData().Apply()}},
		},
		{
			name: "10MiB",
			args: args{opts: []Option{WithSize(10 << 20), WithRandomData().Apply()}},
		},
		{
			name: "10GiB",
			args: args{opts: []Option{WithSize(10 << 30), WithRandomData().Apply()}},
		},
	}
	for _, tt := range tests {
		b.Run(tt.name, func(b *testing.B) {
			got, err := New(tt.args.opts...)
			if err != nil {
				b.Errorf("New() error = %v", err)
				return
			}
			obj := got.Object()
			n, err := io.Copy(io.Discard, obj.Reader)
			if err != nil {
				b.Errorf("ioutil error = %v", err)
				return
			}
			b.SetBytes(n)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				obj = got.Object()
				_, err := io.Copy(io.Discard, obj.Reader)
				if err != nil {
					b.Errorf("New() error = %v", err)
					return
				}
			}
		})
	}
}

func TestObjectNameLength(t *testing.T) {
	// Unconfigured names keep the original format.
	def, err := New(WithRandomData().Apply(), WithPrefixSize(0), WithSize(64))
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		obj := def.Object()
		if !strings.HasSuffix(obj.Name, ".rnd") {
			t.Fatalf("default object name %q missing .rnd suffix", obj.Name)
		}
	}

	for _, tc := range []struct {
		name      string
		opts      []Option
		prefixLen int
	}{
		{name: "no-prefix", opts: []Option{WithPrefixSize(0)}, prefixLen: 0},
		{name: "random-prefix", opts: []Option{WithPrefixSize(8)}, prefixLen: 9},
		{name: "custom-prefix", opts: []Option{WithCustomPrefix("my/prefix"), WithPrefixSize(8)}, prefixLen: 19},
		{name: "custom-prefix-no-random", opts: []Option{WithCustomPrefix("abc")}, prefixLen: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const wantLen = 64
			opts := append([]Option{WithRandomData().Apply(), WithSize(64), WithObjNameLength(wantLen)}, tc.opts...)
			src, err := New(opts...)
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]struct{}{}
			for i := 1; i <= 100; i++ {
				obj := src.Object()
				if len(obj.Name) != wantLen {
					t.Fatalf("object name %q has length %d, want %d", obj.Name, len(obj.Name), wantLen)
				}
				key := obj.Name
				if idx := strings.LastIndex(key, "/"); idx >= 0 {
					key = key[idx+1:]
				}
				if !strings.HasPrefix(key, fmt.Sprintf("%d.", i)) || !strings.HasSuffix(key, ".rnd") {
					t.Fatalf("object name %q does not follow <counter>.<random>.rnd", obj.Name)
				}
				seen[obj.Name] = struct{}{}
			}
			if len(seen) < 90 {
				t.Fatalf("only %d unique names out of 100", len(seen))
			}
		})
	}

	// Random lengths stay within [1, 1024] and cover a wide range.
	for _, tc := range []struct {
		name string
		opts []Option
	}{
		{name: "rand-no-prefix", opts: []Option{WithPrefixSize(0)}},
		{name: "rand-prefix", opts: []Option{WithPrefixSize(8)}},
		{name: "rand-custom-prefix", opts: []Option{WithCustomPrefix("abc"), WithPrefixSize(8)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := append([]Option{WithRandomData().Apply(), WithSize(64), WithRandomObjNameLength(true)}, tc.opts...)
			src, err := New(opts...)
			if err != nil {
				t.Fatal(err)
			}
			minLen, maxLen := 1<<30, 0
			for range 2000 {
				obj := src.Object()
				if len(obj.Name) < 1 || len(obj.Name) > maxObjectNameLen {
					t.Fatalf("object name length %d outside [1, %d]", len(obj.Name), maxObjectNameLen)
				}
				key := obj.Name
				if idx := strings.LastIndex(key, "/"); idx >= 0 {
					key = key[idx+1:]
				}
				if !strings.HasSuffix(key, ".rnd") || strings.Count(key, ".") != 2 {
					t.Fatalf("object name %q does not follow <counter>.<random>.rnd", obj.Name)
				}
				minLen = min(minLen, len(obj.Name))
				maxLen = max(maxLen, len(obj.Name))
			}
			if maxLen-minLen < 500 {
				t.Fatalf("random lengths too narrow: min=%d max=%d", minLen, maxLen)
			}
		})
	}

	// Both options together must be rejected.
	if _, err := New(WithObjNameLength(64), WithRandomObjNameLength(true)); err == nil {
		t.Fatal("expected error when both obj.len and obj.randlen are set")
	}
	if _, err := New(WithRandomObjNameLength(true), WithObjNameLength(64)); err == nil {
		t.Fatal("expected error when both obj.len and obj.randlen are set")
	}
	if _, err := NewFn(WithObjNameLength(64), WithRandomObjNameLength(true)); err == nil {
		t.Fatal("expected error from NewFn when both obj.len and obj.randlen are set")
	}

	// Invalid lengths.
	for _, n := range []int{0, -1, 1025} {
		if _, err := New(WithObjNameLength(n)); err == nil {
			t.Fatalf("expected error for obj.len=%d", n)
		}
	}
	if _, err := New(WithObjNameLength(9), WithPrefixSize(8)); err == nil {
		t.Fatal("expected error when obj.len is not larger than the prefix")
	}
	if _, err := New(WithObjNameLength(12), WithCustomPrefix("abcd")); err == nil {
		t.Fatal("expected error when obj.len is not larger than the custom prefix")
	}
}

func TestSizeFn(t *testing.T) {
	fixed, err := SizeFn(WithRandomData().Apply(), WithSize(1000))
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(1))
	if got := fixed(rng); got != 1000 {
		t.Fatalf("fixed size %d", got)
	}
	random, err := SizeFn(WithRandomData().Apply(), WithMinMaxSize(500, 5000), WithRandomSize(true))
	if err != nil {
		t.Fatal(err)
	}
	equal, err := SizeFn(WithRandomData().Apply(), WithMinMaxSize(4096, 4096), WithRandomSize(true))
	if err != nil {
		t.Fatal(err)
	}
	if got := equal(rng); got != 4096 {
		t.Errorf("equal bounds gave size %d, want 4096", got)
	}
	a, b := rand.New(rand.NewSource(7)), rand.New(rand.NewSource(7))
	for range 100 {
		x, y := random(a), random(b)
		if x != y {
			t.Fatal("same random source gave different sizes")
		}
		if x < 500 || x > 5000 {
			t.Fatalf("size %d outside 500-5000", x)
		}
	}
}
