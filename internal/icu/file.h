#include "unicode/uregex.h"

#ifdef __cplusplus
extern "C" {
#endif

UChar* replace(URegularExpression* regexp, UChar* replacement, int replacementLen, UChar* original, int originalSize, int start, int occurrence, int* returnSize, UErrorCode* status);

// set_stop_flag installs a match callback that stops matching with U_REGEX_STOPPED_BY_CALLER once *flag is non-zero.
// *flag must stay valid for as long as the regexp is used.
void set_stop_flag(URegularExpression* regexp, const int* flag, UErrorCode* status);


#ifdef __cplusplus
} // extern "C"
#endif
