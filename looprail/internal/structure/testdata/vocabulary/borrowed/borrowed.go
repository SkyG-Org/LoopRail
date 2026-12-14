// Package borrowed takes the owner's values by their names.
package borrowed

import "example.com/vocabulary/owner"

// Failed is the owner's word.
const Failed = owner.Failed

// failedToo is the owner's word, through Failed.
const failedToo = Failed

// lineCap is the owner's limit.
var lineCap int64 = owner.LineCap * 1
