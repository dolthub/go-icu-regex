// Copyright 2023 Dolthub, Inc.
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
	"fmt"

	"gopkg.in/src-d/go-errors.v1"

	"github.com/dolthub/go-icu-regex/internal/icu"
)

// Regex is an interface that wraps around the ICU library, exposing ICU's regular expression functionality. It is
// imperative that Regex is closed once it is finished.
//
// The matching operations (IndexOf, Matches, Replace and Substring) stop and return context.Cause(ctx) once their
// |ctx| is done, whatever the limits given to SetLimits.
type Regex interface {
	// SetRegexString sets the string that will later be matched against. This must be called at least once before any other
	// calls are made (except for Close).
	SetRegexString(ctx context.Context, regexStr string, flags RegexFlags) error
	// SetMatchString sets the string that we will either be matching against, or executing the replacements on. This
	// must be called after SetRegexString, but before any other calls.
	SetMatchString(ctx context.Context, matchStr string) error
	// IndexOf returns the index of the previously-set regex matching the previously-set match string. Must call
	// SetRegexString and SetMatchString before this function. `endIndex` determines whether the returned index is at
	// the beginning or end of the match. `start` and `occurrence` start at 1, not 0. `start` and the returned index count
	// characters (Unicode code points). Returns 0 if the index was not found.
	IndexOf(ctx context.Context, start int, occurrence int, endIndex bool) (int, error)
	// Matches returns whether the previously-set regex matches the previously-set match string. Must call
	// SetRegexString and SetMatchString before this function. Unlike the other functions, `start` starts at 0. It counts
	// characters (Unicode code points).
	Matches(ctx context.Context, start int, occurrence int) (bool, error)
	// Replace returns a new string with the replacement string occupying the matched portions of the match string,
	// based on the regex. Position starts at 1, not 0, and counts characters (Unicode code points). Must call
	// SetRegexString and SetMatchString before this function.
	Replace(ctx context.Context, replacementStr string, position int, occurrence int) (string, error)
	// Substring returns the match of the previously-set match string, using the previously-set regex. Must call
	// SetRegexString and SetMatchString before this function. `start` and `occurrence` start at 1, not 0. `start`
	// counts characters (Unicode code points).
	Substring(ctx context.Context, start int, occurrence int) (string, bool, error)
	// SetLimits sets ICU's limits on matching with this regex, for the current regex and those set later.
	// |timeLimit| is in steps of ICU's match engine, typically on the order of a millisecond each. |stackLimit| is the
	// size of the backtrack stack in bytes. 0 means no limit for either. A match that exceeds them returns ErrTimeOut
	// or ErrStackOverflow. Without a call to SetLimits, ICU's defaults apply: no time limit and an 8MB stack.
	SetLimits(timeLimit int32, stackLimit int32) error
	// Close frees up the internal resources. This MUST be called, else a panic will occur at some non-deterministic time.
	Close() error
}

var (
	// ErrRegexNotYetSet is returned when attempting to use another function before the regex has been initialized.
	ErrRegexNotYetSet = errors.NewKind("SetRegexString must be called before any other function")
	// ErrMatchNotYetSet is returned when attempting to use another function before the match string has been set.
	ErrMatchNotYetSet = errors.NewKind("SetMatchString must be called as there is nothing to match against")
	// ErrInvalidRegex is returned when an invalid regex is given
	ErrInvalidRegex = errors.NewKind("the given regular expression is invalid")
	// ErrTimeOut is returned when a match exceeds the time limit given to SetLimits.
	ErrTimeOut = errors.NewKind("Timeout exceeded in regular expression match.")
	// ErrStackOverflow is returned when a match exceeds the stack limit given to SetLimits.
	ErrStackOverflow = errors.NewKind("Overflow in the regular expression backtrack stack.")
)

// RegexFlags are flags to define the behavior of the regular expression. Use OR (|) to combine flags. All flag values
// were taken directly from ICU.
type RegexFlags uint32

const (
	// Enable case insensitive matching.
	RegexFlags_None RegexFlags = 0

	// Enable case insensitive matching.
	RegexFlags_Case_Insensitive RegexFlags = 2

	// Allow white space and comments within patterns.
	RegexFlags_Comments RegexFlags = 4

	// If set, '.' matches line terminators,  otherwise '.' matching stops at line end.
	RegexFlags_Dot_All RegexFlags = 32

	// If set, treat the entire pattern as a literal string. Metacharacters or escape sequences in the input sequence
	// will be given no special meaning.
	//
	// The flag RegexFlags_Case_Insensitive retains its impact on matching when used in conjunction with this flag. The
	// other flags become superfluous.
	RegexFlags_Literal RegexFlags = 16

	// Control behavior of "$" and "^". If set, recognize line terminators within string, otherwise, match only at start
	// and end of input string.
	RegexFlags_Multiline RegexFlags = 8

	// Unix-only line endings. When this mode is enabled, only '\n' is recognized as a line ending in the behavior
	// of ., ^, and $.
	RegexFlags_Unix_Lines RegexFlags = 1

	// Unicode word boundaries. If set, \b uses the Unicode TR 29 definition of word boundaries. Warning: Unicode word
	// boundaries are quite different from traditional regular expression word boundaries.
	// See http://unicode.org/reports/tr29/#Word_Boundaries
	RegexFlags_Unicode_Word RegexFlags = 256

	// Error on Unrecognized backslash escapes. If set, fail with an error on patterns that contain backslash-escaped
	// ASCII letters without a known special meaning. If this flag is not set, these escaped letters represent
	// themselves.
	RegexFlags_Error_On_Unknown_Escapes RegexFlags = 512
)

// CreateRegex creates a Regex. |stringBufferInBytes| is a hint to allocate string buffers
// for a certain size to avoid reallocation in the future, but is currently unused by the
// primary implementation.
func CreateRegex(stringBufferInBytes uint32) Regex {
	return &privateRegex{}
}

// privateRegex is the private implementation of the Regex interface.
type privateRegex struct {
	regexPtr *icu.URegularExpression
	regexStr icu.UCharStr
	matchStr icu.UCharStr
	matchSet bool

	limitsSet  bool
	timeLimit  int32
	stackLimit int32

	// stop is polled by ICU while matching. It is set once the watched context is done.
	stop *icu.StopFlag
	// watched is the Done channel of the context that sets |stop|, and unwatch stops watching it. The watch is kept
	// across matches, since a regex is typically used many times under the same context.
	watched <-chan struct{}
	unwatch func()
}

var _ Regex = (*privateRegex)(nil)

// SetRegexString implements the interface Regex.
func (pr *privateRegex) SetRegexString(ctx context.Context, regexStr string, flags RegexFlags) (err error) {
	if pr.regexPtr != nil {
		pr.regexPtr.Free()
		pr.regexPtr = nil
	}

	pr.regexStr.SetString(regexStr)
	pr.matchSet = false

	// Create the URegularExpression*
	errorCode := icu.UErrorCode(0)
	regex := icu.Uregex_open(&pr.regexStr, uint32(flags), &errorCode)
	if errorCode > 0 {
		return ErrInvalidRegex.New()
	}
	pr.regexPtr = regex
	if pr.stop == nil {
		pr.stop = icu.NewStopFlag()
	}
	icu.Uregex_setStopFlag(regex, pr.stop, &errorCode)
	if errorCode > 0 {
		return fmt.Errorf("unexpected UErrorCode from uregex_setMatchCallback: %d", errorCode)
	}
	if pr.limitsSet {
		return pr.applyLimits()
	}
	return nil
}

// SetLimits implements the interface Regex.
func (pr *privateRegex) SetLimits(timeLimit int32, stackLimit int32) error {
	if timeLimit < 0 || stackLimit < 0 {
		return fmt.Errorf("regex limits must not be negative: time limit %d, stack limit %d", timeLimit, stackLimit)
	}
	pr.limitsSet = true
	pr.timeLimit = timeLimit
	pr.stackLimit = stackLimit
	if pr.regexPtr != nil {
		return pr.applyLimits()
	}
	return nil
}

func (pr *privateRegex) applyLimits() error {
	var errorCode icu.UErrorCode
	icu.Uregex_setTimeLimit(pr.regexPtr, pr.timeLimit, &errorCode)
	if errorCode > 0 {
		return fmt.Errorf("unexpected UErrorCode from uregex_setTimeLimit: %d", errorCode)
	}
	icu.Uregex_setStackLimit(pr.regexPtr, pr.stackLimit, &errorCode)
	if errorCode > 0 {
		return fmt.Errorf("unexpected UErrorCode from uregex_setStackLimit: %d", errorCode)
	}
	return nil
}

// watch makes |pr.stop| follow |ctx|, so that a match stops once |ctx| is done.
func (pr *privateRegex) watch(ctx context.Context) {
	var done <-chan struct{}
	if ctx != nil {
		done = ctx.Done()
	}
	if done == pr.watched {
		return
	}
	pr.stopWatching()
	if done == nil {
		return
	}
	fired := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		pr.stop.Set(true)
		close(fired)
	})
	pr.watched = done
	pr.unwatch = func() {
		if !stop() {
			// Wait, so that a late Set(true) can't stop a match under the next context.
			<-fired
		}
	}
}

func (pr *privateRegex) stopWatching() {
	if pr.unwatch != nil {
		pr.unwatch()
		pr.unwatch = nil
	}
	pr.watched = nil
	if pr.stop != nil {
		pr.stop.Set(false)
	}
}

// matchError returns the error for an ICU error code from a matching operation, or nil if there was no error.
func matchError(ctx context.Context, errorCode icu.UErrorCode, op string) error {
	switch {
	case errorCode <= 0:
		return nil
	case errorCode == icu.U_REGEX_TIME_OUT:
		return ErrTimeOut.New()
	case errorCode == icu.U_REGEX_STACK_OVERFLOW:
		return ErrStackOverflow.New()
	case errorCode == icu.U_REGEX_STOPPED_BY_CALLER && ctx != nil && context.Cause(ctx) != nil:
		return context.Cause(ctx)
	default:
		return fmt.Errorf("unexpected UErrorCode from %s: %d (%s)", op, errorCode, icu.ErrorName(errorCode))
	}
}

// SetMatchString implements the interface Regex.
func (pr *privateRegex) SetMatchString(ctx context.Context, matchStr string) (err error) {
	// Check for the regex pointer first
	if pr.regexPtr == nil {
		return ErrRegexNotYetSet.New()
	}

	pr.matchStr.SetString(matchStr)
	pr.matchSet = true

	// Set the text on the URegularExpression*
	errorCode := icu.UErrorCode(0)
	icu.Uregex_setText(pr.regexPtr, &pr.matchStr, &errorCode)
	if errorCode > 0 {
		return fmt.Errorf("unexpected UErrorCode from uregex_setText: %d", errorCode)
	}
	return nil
}

// IndexOf implements the interface Regex.
func (pr *privateRegex) IndexOf(ctx context.Context, start int, occurrence int, endIndex bool) (int, error) {
	// Check for the regex pointer first
	if pr.regexPtr == nil {
		return 0, ErrRegexNotYetSet.New()
	}

	// Check that the match string has been set
	if !pr.matchSet {
		return 0, ErrMatchNotYetSet.New()
	}

	// Look for a match
	var errorCode icu.UErrorCode
	pr.watch(ctx)
	ok := icu.Uregex_find(pr.regexPtr, pr.matchStr.CodePointToIndex(start-1), &errorCode)
	for i := 1; i < occurrence && ok; i++ {
		ok = icu.Uregex_findNext(pr.regexPtr, &errorCode)
	}
	if errorCode == icu.U_INDEX_OUTOFBOUNDS_ERROR {
		// A start past the end of the string finds no match.
		return 0, nil
	}
	if err := matchError(ctx, errorCode, "uregex_find/uregex_findNext"); err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}

	// Get the index of the match
	var index int
	if endIndex {
		index32 := icu.Uregex_end(pr.regexPtr, 0, &errorCode)
		index = int(index32)
	} else {
		index32 := icu.Uregex_start(pr.regexPtr, 0, &errorCode)
		index = int(index32)
	}
	if errorCode > 0 {
		return 0, fmt.Errorf("unexpected UErrorCode from uregex_start/uregex_end: %d", errorCode)
	}

	return pr.matchStr.IndexToCodePoint(index) + 1, nil
}

// Matches implements the interface Regex.
func (pr *privateRegex) Matches(ctx context.Context, start int, occurrence int) (ok bool, err error) {
	// Check for the regex pointer first
	if pr.regexPtr == nil {
		return false, ErrRegexNotYetSet.New()
	}

	// Check that the match string has been set
	if !pr.matchSet {
		return false, ErrMatchNotYetSet.New()
	}

	// Return if we found a match
	var errorCode icu.UErrorCode
	pr.watch(ctx)
	ok = icu.Uregex_find(pr.regexPtr, pr.matchStr.CodePointToIndex(start), &errorCode)
	for i := 1; i < occurrence && ok; i++ {
		ok = icu.Uregex_findNext(pr.regexPtr, &errorCode)
	}
	if err := matchError(ctx, errorCode, "uregex_find/uregex_findNext"); err != nil {
		return false, err
	}
	return ok, nil
}

// Replace implements the interface Regex.
func (pr *privateRegex) Replace(ctx context.Context, replacement string, start int, occurrence int) (replacedStr string, err error) {
	// Check for the regex pointer first
	if pr.regexPtr == nil {
		return "", ErrRegexNotYetSet.New()
	}

	// Check that the match string has been set
	if !pr.matchSet {
		return "", ErrMatchNotYetSet.New()
	}

	var errorCode icu.UErrorCode
	pr.watch(ctx)
	res := icu.Replace(pr.regexPtr, replacement, &pr.matchStr, pr.matchStr.CodePointToIndex(start-1), occurrence, &errorCode)
	if err := matchError(ctx, errorCode, "replace"); err != nil {
		return "", err
	}
	return res, nil
}

// Substring implements the interface Regex.
func (pr *privateRegex) Substring(ctx context.Context, start int, occurrence int) (string, bool, error) {
	// Check for the regex pointer first
	if pr.regexPtr == nil {
		return "", false, ErrRegexNotYetSet.New()
	}

	// Check that the match string has been set
	if !pr.matchSet {
		return "", false, ErrMatchNotYetSet.New()
	}

	// Look for a match
	var errorCode icu.UErrorCode
	pr.watch(ctx)
	ok := icu.Uregex_find(pr.regexPtr, pr.matchStr.CodePointToIndex(start-1), &errorCode)
	for i := 1; i < occurrence && ok; i++ {
		ok = icu.Uregex_findNext(pr.regexPtr, &errorCode)
	}
	if errorCode == icu.U_INDEX_OUTOFBOUNDS_ERROR {
		// A start past the end of the string finds no match.
		return "", false, nil
	}
	if err := matchError(ctx, errorCode, "uregex_find/uregex_findNext"); err != nil {
		return "", false, err
	}
	if !ok {
		return "", false, nil
	}

	// Get the bounds of the match
	idxStart := icu.Uregex_start(pr.regexPtr, 0, &errorCode)
	idxEnd := icu.Uregex_end(pr.regexPtr, 0, &errorCode)
	if errorCode > 0 {
		return "", false, fmt.Errorf("unexpected UErrorCode from uregex_start/uregex_end: %d", errorCode)
	}

	return pr.matchStr.GetSubstring(int(idxStart), int(idxEnd)), true, nil
}

// Close implements the interface Regex.
func (pr *privateRegex) Close() (err error) {
	if pr == nil {
		return nil
	}
	if pr.regexPtr != nil {
		pr.regexPtr.Free()
		pr.regexPtr = nil
	}
	pr.stopWatching()
	if pr.stop != nil {
		pr.stop.Free()
		pr.stop = nil
	}
	pr.matchStr.Free()
	pr.regexStr.Free()
	return nil
}
