package icu

// #cgo CXXFLAGS: -std=c++17
// #cgo !windows LDFLAGS: -licui18n -licuuc -licudata
// #cgo icu_static CPPFLAGS: -DU_STATIC_IMPLEMENTATION
// #cgo windows,icu_static LDFLAGS: -lsicuin -lsicuuc -lsicudt
// #cgo windows,!icu_static LDFLAGS: -licuin -licuuc -licudt
// #include "unicode/uregex.h"
// #include "unicode/utypes.h"
// #include <stdlib.h>
// #include "file.h"
import "C"

import (
	"runtime"
	"sync/atomic"
	"unicode/utf16"
	"unsafe"
)

type URegularExpression struct {
	ptr     *C.URegularExpression
	cleanup runtime.Cleanup
}

type UErrorCode C.UErrorCode

func Uregex_open(str *UCharStr, flags uint32, uerr *UErrorCode) *URegularExpression {
	res := new(URegularExpression)
	var ec C.UErrorCode
	res.ptr = C.uregex_open(str.ptr, C.int32_t(str.len), C.uint32_t(flags), nil, &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
	res.cleanup = runtime.AddCleanup(res, func(ptr *C.URegularExpression) {
		C.uregex_close(ptr)
	}, res.ptr)
	return res
}

func (re *URegularExpression) Free() {
	re.cleanup.Stop()
	C.uregex_close(re.ptr)
}

func Uregex_start(regex *URegularExpression, group int, uerr *UErrorCode) (idx int32) {
	var ec C.UErrorCode
	res := C.uregex_start(regex.ptr, C.int32_t(group), &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
	return int32(res)
}

func Uregex_end(regex *URegularExpression, group int, uerr *UErrorCode) (idx int32) {
	var ec C.UErrorCode
	res := C.uregex_end(regex.ptr, C.int32_t(group), &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
	return int32(res)
}

func Uregex_find(regex *URegularExpression, startIndex int, uerr *UErrorCode) (ok bool) {
	var ec C.UErrorCode
	res := C.uregex_find(regex.ptr, C.int32_t(startIndex), &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
	return res != 0
}

func Uregex_findNext(regex *URegularExpression, uerr *UErrorCode) (ok bool) {
	var ec C.UErrorCode
	res := C.uregex_findNext(regex.ptr, &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
	return res != 0
}

func Uregex_setText(regex *URegularExpression, str *UCharStr, uerr *UErrorCode) {
	var ec C.UErrorCode
	C.uregex_setText(regex.ptr, str.ptr, C.int32_t(str.len), &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
}

func Uregex_setTimeLimit(regex *URegularExpression, limit int32, uerr *UErrorCode) {
	var ec C.UErrorCode
	C.uregex_setTimeLimit(regex.ptr, C.int32_t(limit), &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
}

func Uregex_setStackLimit(regex *URegularExpression, limit int32, uerr *UErrorCode) {
	var ec C.UErrorCode
	C.uregex_setStackLimit(regex.ptr, C.int32_t(limit), &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
}

// Uregex_setStopFlag makes matching with |regex| stop with U_REGEX_STOPPED_BY_CALLER while |flag| is set. ICU checks
// the flag every 10,000 match steps, from C. |flag| must not be freed while |regex| is in use.
func Uregex_setStopFlag(regex *URegularExpression, flag *StopFlag, uerr *UErrorCode) {
	var ec C.UErrorCode
	C.set_stop_flag(regex.ptr, flag.ptr, &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
}

// StopFlag is a flag in C memory, so that ICU can keep a pointer to it between calls.
type StopFlag struct {
	ptr     *C.int
	cleanup runtime.Cleanup
}

func NewStopFlag() *StopFlag {
	f := &StopFlag{ptr: (*C.int)(C.calloc(1, C.sizeof_int))}
	f.cleanup = runtime.AddCleanup(f, func(ptr *C.int) {
		C.free(unsafe.Pointer(ptr))
	}, f.ptr)
	return f
}

// Set sets or clears the flag. It may be called concurrently with a match that reads the flag.
func (f *StopFlag) Set(stop bool) {
	var v int32
	if stop {
		v = 1
	}
	atomic.StoreInt32((*int32)(unsafe.Pointer(f.ptr)), v)
}

func (f *StopFlag) Free() {
	f.cleanup.Stop()
	C.free(unsafe.Pointer(f.ptr))
	f.ptr = nil
}

// ErrorName returns ICU's name for |code|, such as "U_INDEX_OUTOFBOUNDS_ERROR".
func ErrorName(code UErrorCode) string {
	return C.GoString(C.u_errorName(C.UErrorCode(code)))
}

const (
	U_INDEX_OUTOFBOUNDS_ERROR UErrorCode = C.U_INDEX_OUTOFBOUNDS_ERROR
	U_REGEX_STACK_OVERFLOW    UErrorCode = C.U_REGEX_STACK_OVERFLOW
	U_REGEX_TIME_OUT          UErrorCode = C.U_REGEX_TIME_OUT
	U_REGEX_STOPPED_BY_CALLER UErrorCode = C.U_REGEX_STOPPED_BY_CALLER
)

// Replace returns |original| with matches of |regex| replaced. On an ICU error it sets |uerr| and returns |original|.
func Replace(regex *URegularExpression, replacement string, original *UCharStr, start int, occurrence int, uerr *UErrorCode) string {
	var replacementStr UCharStr
	replacementStr.SetString(replacement)
	defer replacementStr.Free()
	var res UCharStr
	var resLen C.int
	var ec C.UErrorCode
	res.ptr = C.replace(regex.ptr, replacementStr.ptr, C.int(replacementStr.len), original.ptr, C.int(original.len), C.int(start), C.int(occurrence), &resLen, &ec)
	if uerr != nil {
		*uerr = UErrorCode(ec)
	}
	res.len = int(resLen)
	if res.ptr != original.ptr {
		// replace will not allocate if there is no match, returning original instead.
		// we return a non-owning reference here if that is the case, but need to take
		// ownership of the storage if it is newly allocated for us.
		res.cap = int(resLen)
	}
	defer res.Free()
	return res.GetString()
}

// A small wrapper around an allocated blob of memory and a populated *UChar.
type UCharStr struct {
	ptr *C.UChar
	len int
	// If cap != 0, this UCharStr owns the ptr and is responsible for deallocating it.
	cap int

	cleanup runtime.Cleanup
}

func (s *UCharStr) SetString(str string) {
	uints := utf16.Encode([]rune(str))
	sz := len(uints) + 1
	s.alloc(sz)
	var i int
	for i = 0; i < len(uints); i++ {
		*(*C.UChar)(unsafe.Pointer(uintptr(unsafe.Pointer(s.ptr)) + uintptr(i)*C.sizeof_UChar)) = C.UChar(uints[i])
	}
	*(*C.UChar)(unsafe.Pointer(uintptr(unsafe.Pointer(s.ptr)) + uintptr(i)*C.sizeof_UChar)) = C.UChar(0)
	s.len = len(uints)
}

func (s *UCharStr) GetString() string {
	codeunits := make([]uint16, s.len)
	for i := 0; i < s.len; i++ {
		codeunits[i] = uint16(*(*C.UChar)(unsafe.Pointer(uintptr(unsafe.Pointer(s.ptr)) + uintptr(i)*C.sizeof_UChar)))
	}
	return string(utf16.Decode(codeunits))
}

func (s *UCharStr) GetSubstring(start, end int) string {
	return s.slice(start, end).GetString()
}

// CodePointToIndex returns the UTF-16 index of the code point at the 0-based code point offset |cp|.
//
// ICU takes UTF-16 indexes, which must not fall between the two halves of a surrogate pair. The result of this function
// always falls on a code point boundary. Offsets that are negative
// are returned unchanged, and offsets past the end of the string are returned as the same distance past the end of the
// UTF-16 string, so that ICU's own range checks on them still apply.
func (s *UCharStr) CodePointToIndex(cp int) int {
	if cp <= 0 {
		return cp
	}
	units := s.units()
	i := 0
	for ; cp > 0 && i < len(units); cp-- {
		i += codePointWidth(units, i)
	}
	return i + cp
}

// IndexToCodePoint returns the 0-based code point offset of the UTF-16 index |idx|. It is the inverse of
// CodePointToIndex for indexes within the string that fall on a code point boundary, such as those returned by ICU.
// Negative indexes are returned unchanged.
func (s *UCharStr) IndexToCodePoint(idx int) int {
	if idx <= 0 {
		return idx
	}
	units := s.units()
	if idx > len(units) {
		return idx - len(units) + s.IndexToCodePoint(len(units))
	}
	cp := 0
	for i := 0; i < idx; cp++ {
		i += codePointWidth(units, i)
	}
	return cp
}

// codePointWidth returns the number of UTF-16 code units in the code point starting at units[i].
func codePointWidth(units []uint16, i int) int {
	if utf16.IsSurrogate(rune(units[i])) && units[i] < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
		return 2
	}
	return 1
}

// units returns a view of the UTF-16 code units of s. It must not be used after s is modified or freed.
func (s *UCharStr) units() []uint16 {
	if s.len == 0 {
		return nil
	}
	return unsafe.Slice((*uint16)(unsafe.Pointer(s.ptr)), s.len)
}

func (s *UCharStr) alloc(sz int) {
	if sz < 64 {
		sz = 64
	}
	if sz > s.cap {
		s.Free()
		s.cap = NextPow2(sz)
		s.ptr = (*C.UChar)(C.malloc(C.size_t(s.cap * C.sizeof_UChar)))
		s.cleanup = runtime.AddCleanup(s, func(ptr *C.UChar) {
			C.free(unsafe.Pointer(ptr))
		}, s.ptr)
	}
}

func (s *UCharStr) Free() {
	if s.cap > 0 {
		s.cleanup.Stop()
		C.free(unsafe.Pointer(s.ptr))
		s.cap = 0
		s.ptr = nil
		s.len = 0
	}
}

func (s *UCharStr) slice(start, end int) *UCharStr {
	// slice never owns the storage and must not outlive the owning *UCharStr, including a SetString called on it.
	var res UCharStr
	res.len = end - start
	res.ptr = (*C.UChar)(unsafe.Pointer(uintptr(unsafe.Pointer(s.ptr)) + 2*uintptr(start)))
	return &res
}

func NextPow2(i int) int {
	ui := uint32(i)
	ui--
	ui |= ui >> 1
	ui |= ui >> 2
	ui |= ui >> 4
	ui |= ui >> 8
	ui |= ui >> 16
	ui++
	return int(ui)
}
