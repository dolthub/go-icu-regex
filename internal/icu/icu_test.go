package icu

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNextPow2(t *testing.T) {
	assert.Equal(t, 32, NextPow2(32))
	assert.Equal(t, 64, NextPow2(33))
}

func TestUCharStr(t *testing.T) {
	var s UCharStr
	defer s.Free()
	assert.Equal(t, 0, s.len)
	assert.Equal(t, 0, s.cap)
	assert.Equal(t, "", s.GetString())
	s.SetString("hello, world!")
	assert.Equal(t, 13, s.len)
	assert.Equal(t, 64, s.cap)
	assert.Equal(t, "hello, world!", s.GetString())
	s.SetString("hello, world! this is a longer string and it requires a reallocation. we just keep adding words until it is bigger than 64 characters.")
	assert.Equal(t, 134, s.len)
	assert.Equal(t, 256, s.cap)
	assert.Equal(t, "hello, world! this is a longer string and it requires a reallocation. we just keep adding words until it is bigger than 64 characters.", s.GetString())
	s.SetString("hello, world!")
	assert.Equal(t, 13, s.len)
	assert.Equal(t, 256, s.cap)
	assert.Equal(t, "hello, world!", s.GetString())

	assert.Equal(t, "hello", s.GetSubstring(0,5))
	assert.Equal(t, "ello", s.GetSubstring(1,5))
	assert.Equal(t, "world", s.GetSubstring(7, 12))
}

func TestUCharStrCodePointIndex(t *testing.T) {
	var s UCharStr
	defer s.Free()

	// No string set.
	assert.Equal(t, 0, s.CodePointToIndex(0))
	assert.Equal(t, 2, s.CodePointToIndex(2))
	assert.Equal(t, -1, s.CodePointToIndex(-1))
	assert.Equal(t, 0, s.IndexToCodePoint(0))
	assert.Equal(t, 2, s.IndexToCodePoint(2))

	// U+1F600 is the surrogate pair D83D DE00.
	s.SetString("😀 a😀")
	assert.Equal(t, 6, s.len)
	for _, tc := range []struct{ cp, idx int }{
		{-1, -1}, {0, 0}, {1, 2}, {2, 3}, {3, 4}, {4, 6}, {5, 7}, {7, 9},
	} {
		assert.Equal(t, tc.idx, s.CodePointToIndex(tc.cp), "CodePointToIndex(%d)", tc.cp)
		assert.Equal(t, tc.cp, s.IndexToCodePoint(tc.idx), "IndexToCodePoint(%d)", tc.idx)
	}
	// An index inside a surrogate pair counts that whole code point.
	assert.Equal(t, 1, s.IndexToCodePoint(1))
	assert.Equal(t, 4, s.IndexToCodePoint(5))

	// Strings without supplementary characters map one to one.
	s.SetString("héllo €")
	for i := -1; i <= 9; i++ {
		assert.Equal(t, i, s.CodePointToIndex(i))
		assert.Equal(t, i, s.IndexToCodePoint(i))
	}
}
