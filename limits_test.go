// Copyright 2026 Dolthub, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package regex

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// catastrophic backtracks exponentially in the length of a string of 'a's. At 40 it would run for hours unbounded.
const catastrophic = `^(a+)+$x`

var catastrophicText = strings.Repeat("a", 40)

// matchOp runs one of the matching operations and returns its error.
type matchOp struct {
	name string
	run  func(ctx context.Context, re Regex) error
}

var matchOps = []matchOp{
	{"Matches", func(ctx context.Context, re Regex) error {
		_, err := re.Matches(ctx, 0, 0)
		return err
	}},
	{"IndexOf", func(ctx context.Context, re Regex) error {
		_, err := re.IndexOf(ctx, 1, 0, false)
		return err
	}},
	{"Substring", func(ctx context.Context, re Regex) error {
		_, _, err := re.Substring(ctx, 1, 1)
		return err
	}},
	{"Replace first occurrence", func(ctx context.Context, re Regex) error {
		_, err := re.Replace(ctx, "b", 1, 1)
		return err
	}},
	{"Replace all occurrences", func(ctx context.Context, re Regex) error {
		_, err := re.Replace(ctx, "b", 1, 0)
		return err
	}},
	{"Replace second occurrence", func(ctx context.Context, re Regex) error {
		_, err := re.Replace(ctx, "b", 1, 2)
		return err
	}},
}

func newLimitedRegex(t testing.TB, timeLimit, stackLimit int32, pattern, text string) Regex {
	ctx := context.Background()
	re := CreateRegex(0)
	t.Cleanup(func() { require.NoError(t, re.Close()) })
	require.NoError(t, re.SetLimits(timeLimit, stackLimit))
	require.NoError(t, re.SetRegexString(ctx, pattern, RegexFlags_None))
	require.NoError(t, re.SetMatchString(ctx, text))
	return re
}

func TestTimeLimit(t *testing.T) {
	for _, op := range matchOps {
		t.Run(op.name, func(t *testing.T) {
			re := newLimitedRegex(t, 32, 8000000, catastrophic, catastrophicText)
			start := time.Now()
			err := op.run(context.Background(), re)
			require.True(t, ErrTimeOut.Is(err), "%v", err)
			require.Less(t, time.Since(start), 2*time.Second)
		})
	}

	t.Run("set after the regex", func(t *testing.T) {
		ctx := context.Background()
		re := CreateRegex(0)
		defer re.Close()
		require.NoError(t, re.SetRegexString(ctx, catastrophic, RegexFlags_None))
		require.NoError(t, re.SetLimits(32, 0))
		require.NoError(t, re.SetMatchString(ctx, catastrophicText))
		_, err := re.Matches(ctx, 0, 0)
		require.True(t, ErrTimeOut.Is(err), "%v", err)

		// The limits carry over to a new regex.
		require.NoError(t, re.SetRegexString(ctx, "(a*)*b", RegexFlags_None))
		require.NoError(t, re.SetMatchString(ctx, catastrophicText))
		_, err = re.Matches(ctx, 0, 0)
		require.True(t, ErrTimeOut.Is(err), "%v", err)
	})

	t.Run("normal matches are unaffected", func(t *testing.T) {
		ctx := context.Background()
		re := newLimitedRegex(t, 32, 8000000, "a(b+)c", "xxabbbcxxabcx")
		ok, err := re.Matches(ctx, 0, 0)
		require.NoError(t, err)
		require.True(t, ok)
		idx, err := re.IndexOf(ctx, 1, 2, false)
		require.NoError(t, err)
		require.Equal(t, 10, idx)
		s, ok, err := re.Substring(ctx, 1, 1)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, "abbbc", s)
		s, err = re.Replace(ctx, "Z", 1, 0)
		require.NoError(t, err)
		require.Equal(t, "xxZxxZx", s)
	})

	t.Run("negative limits", func(t *testing.T) {
		re := CreateRegex(0)
		defer re.Close()
		require.Error(t, re.SetLimits(-1, 0))
		require.Error(t, re.SetLimits(0, -1))
	})
}

func TestStackLimit(t *testing.T) {
	// Each repetition of the group pushes a backtrack frame, so a long enough input overflows any stack limit.
	text := strings.Repeat("a", 2000000)
	for _, op := range matchOps {
		t.Run(op.name, func(t *testing.T) {
			re := newLimitedRegex(t, 0, 8000000, "^(a|b)*c", text)
			err := op.run(context.Background(), re)
			require.True(t, ErrStackOverflow.Is(err), "%v", err)
		})
	}

	t.Run("default stack limit", func(t *testing.T) {
		// Without SetLimits, ICU's default 8MB stack still applies, and overflowing it is an error rather than no
		// match.
		ctx := context.Background()
		re := CreateRegex(0)
		defer re.Close()
		require.NoError(t, re.SetRegexString(ctx, "^(a|b)*c", RegexFlags_None))
		require.NoError(t, re.SetMatchString(ctx, text))
		for _, op := range matchOps {
			err := op.run(ctx, re)
			require.True(t, ErrStackOverflow.Is(err), "%s: %v", op.name, err)
		}
	})
}

func TestContextCancellation(t *testing.T) {
	for _, op := range matchOps {
		t.Run(op.name, func(t *testing.T) {
			// No time limit: only the cancellation stops the match.
			re := newLimitedRegex(t, 0, 0, catastrophic, catastrophicText)
			cause := errors.New("query killed")
			ctx, cancel := context.WithCancelCause(context.Background())
			timer := time.AfterFunc(100*time.Millisecond, func() { cancel(cause) })
			defer timer.Stop()
			start := time.Now()
			err := op.run(ctx, re)
			require.ErrorIs(t, err, cause)
			require.Less(t, time.Since(start), 2*time.Second)

			// Later operations under the cancelled context stop too.
			err = op.run(ctx, re)
			require.ErrorIs(t, err, cause)

			// The regex still works under a new context.
			ctx2, cancel2 := context.WithCancel(context.Background())
			defer cancel2()
			require.NoError(t, re.SetRegexString(ctx2, "a+", RegexFlags_None))
			require.NoError(t, re.SetMatchString(ctx2, "xaaa"))
			ok, err := re.Matches(ctx2, 0, 0)
			require.NoError(t, err)
			require.True(t, ok)
			ok, err = re.Matches(context.Background(), 0, 0)
			require.NoError(t, err)
			require.True(t, ok)
		})
	}

	t.Run("deadline", func(t *testing.T) {
		re := newLimitedRegex(t, 0, 0, catastrophic, catastrophicText)
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_, err := re.Matches(ctx, 0, 0)
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})

	t.Run("cancelled before the match", func(t *testing.T) {
		re := newLimitedRegex(t, 0, 0, catastrophic, catastrophicText)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := re.Matches(ctx, 0, 0)
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("an earlier context does not stop later matches", func(t *testing.T) {
		ctx := context.Background()
		re := newLimitedRegex(t, 0, 0, "a+", "xaaa")
		ctx1, cancel1 := context.WithCancel(ctx)
		ok, err := re.Matches(ctx1, 0, 0)
		require.NoError(t, err)
		require.True(t, ok)
		// ctx1 is still watched after the match; cancelling it now must not leak into a match under ctx2.
		ctx2, cancel2 := context.WithCancel(ctx)
		defer cancel2()
		cancel1()
		for i := 0; i < 100; i++ {
			ok, err = re.Matches(ctx2, 0, 0)
			require.NoError(t, err)
			require.True(t, ok)
		}
	})

	t.Run("close while watching", func(t *testing.T) {
		re := CreateRegex(0)
		ctx, cancel := context.WithCancel(context.Background())
		require.NoError(t, re.SetRegexString(ctx, "a+", RegexFlags_None))
		require.NoError(t, re.SetMatchString(ctx, "aaa"))
		_, err := re.Matches(ctx, 0, 0)
		require.NoError(t, err)
		require.NoError(t, re.Close())
		cancel()
	})
}

func TestContextCancellationConcurrent(t *testing.T) {
	// Many regexes, each used under its own sequence of contexts, some cancelled mid-match.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			re := CreateRegex(0)
			defer re.Close()
			for j := 0; j < 50; j++ {
				ctx, cancel := context.WithCancel(context.Background())
				if j%2 == 0 {
					_ = re.SetRegexString(ctx, catastrophic, RegexFlags_None)
					_ = re.SetMatchString(ctx, catastrophicText)
					time.AfterFunc(time.Millisecond, cancel)
					if _, err := re.Matches(ctx, 0, 0); !errors.Is(err, context.Canceled) {
						t.Errorf("expected context.Canceled, got %v", err)
					}
				} else {
					_ = re.SetRegexString(ctx, "a+", RegexFlags_None)
					_ = re.SetMatchString(ctx, "aaa")
					if ok, err := re.Matches(ctx, 0, 0); err != nil || !ok {
						t.Errorf("expected a match, got %v, %v", ok, err)
					}
				}
				cancel()
			}
		}()
	}
	wg.Wait()
}

func BenchmarkMatches(b *testing.B) {
	b.Run("background context", func(b *testing.B) {
		re := newLimitedRegex(b, 32, 8000000, "a(b+)c", "xxabbbcxx")
		ctx := context.Background()
		for b.Loop() {
			_, _ = re.Matches(ctx, 0, 0)
		}
	})
	b.Run("cancellable context", func(b *testing.B) {
		re := newLimitedRegex(b, 32, 8000000, "a(b+)c", "xxabbbcxx")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		for b.Loop() {
			_, _ = re.Matches(ctx, 0, 0)
		}
	})
	b.Run("new context per match", func(b *testing.B) {
		re := newLimitedRegex(b, 32, 8000000, "a(b+)c", "xxabbbcxx")
		for b.Loop() {
			ctx, cancel := context.WithCancel(context.Background())
			_, _ = re.Matches(ctx, 0, 0)
			cancel()
		}
	})
}

func TestReplaceErrors(t *testing.T) {
	// ICU errors from the replacement string are returned, rather than a truncated result.
	ctx := context.Background()
	for _, tc := range []struct {
		replacement string
		errName     string
	}{
		{"$9", "U_INDEX_OUTOFBOUNDS_ERROR"},
		{"x$", "U_REGEX_INVALID_CAPTURE_GROUP_NAME"},
		{"${foo}", "U_REGEX_INVALID_CAPTURE_GROUP_NAME"},
	} {
		t.Run(tc.replacement, func(t *testing.T) {
			re := newLimitedRegex(t, 32, 8000000, "b", "abc")
			_, err := re.Replace(ctx, tc.replacement, 1, 0)
			require.ErrorContains(t, err, tc.errName)
		})
	}
}

func TestStartPastEnd(t *testing.T) {
	// A start past the end of the string is no match for IndexOf and Substring, as before limits were added.
	ctx := context.Background()
	re := newLimitedRegex(t, 32, 8000000, "b", "abc")
	idx, err := re.IndexOf(ctx, 10, 1, false)
	require.NoError(t, err)
	require.Equal(t, 0, idx)
	s, ok, err := re.Substring(ctx, 10, 1)
	require.NoError(t, err)
	require.False(t, ok)
	require.Equal(t, "", s)
}
