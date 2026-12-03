**Needs changes: one problem to fix before merging, and one more worth fixing.**

Example review: one error, one warning, and one informational finding. These are synthetic fixtures, not findings about this repository.

**1. Retry duplicates a write**
<sub>Must fix</sub>

A retry after a timeout sends the write again with a new request ID. Reuse the request ID when retrying.

**2. Timeout recovery is untested**
<sub>Should fix</sub>

The suite covers only the successful response. Add a case for a timeout after the server accepts the write.

**3. Delivery remains ordered**
<sub>Note</sub>

Events still arrive in sequence. Preserve per-run ordering during the change.

<!-- humagen.review.v2 verdict=request_changes errors=1 warnings=1 info=1 -->