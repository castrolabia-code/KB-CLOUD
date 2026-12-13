package com.castrolabs.kbcloud.core

/** A failed API call. [status] 0 means the server could not be reached; [code] is a stable ErrorCode. */
class ApiException(val status: Int, val code: String, message: String, cause: Throwable? = null) : Exception(message, cause) {
    val transient get() = status == 0 || status >= 500 || status == 429 || code == "service_unavailable" || code == "storage.area_unavailable"

    companion object {
        fun unreachable(cause: Throwable) = ApiException(0, "service_unavailable", "server unreachable", cause)
    }
}

/** The server confirmed a different offset than the one sent (409 upload.offset_mismatch). */
class UploadOffsetException(val expected: Long) : Exception("upload offset mismatch")
