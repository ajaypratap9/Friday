package com.ajay.friday.devices

data class RawDeviceNotification(
    val packageName: String,
    val title: String,
    val previewText: String,
    val category: String = "",
)

data class FilteredNotificationDecision(
    val allowed: Boolean,
    val redactedSummary: String,
    val blockedReason: String = "",
)

/**
 * Filters NotificationListener alerts locally using package allowlist enforcement and strict
 * exclusion of OTPs, verification codes, and financial alerts before any summary leaves the device (R03, R14).
 */
class NotificationFilter(
    private val allowedPackages: MutableSet<String> = mutableSetOf("com.whatsapp", "com.Slack", "com.google.android.gm"),
) {
    private val sensitiveKeywords = listOf(
        "otp",
        "one-time password",
        "verification code",
        "auth code",
        "cvv",
        "pin ",
        "upi",
        "bank",
        "debited",
        "credited",
        "account balance",
        "a/c ",
    )

    fun explanationText(): String =
        "Notification access filters only allowlisted apps locally and strictly hides OTPs, PINs, and banking alerts."

    fun isPackageAllowed(packageName: String): Boolean =
        allowedPackages.contains(packageName.trim())

    fun filterNotification(raw: RawDeviceNotification): FilteredNotificationDecision {
        val pkg = raw.packageName.trim()
        if (!isPackageAllowed(pkg)) {
            return FilteredNotificationDecision(
                allowed = false,
                redactedSummary = "",
                blockedReason = "PACKAGE_NOT_IN_ALLOWLIST",
            )
        }
        val combined = "${raw.title} ${raw.previewText} ${raw.category}".lowercase()
        if (sensitiveKeywords.any { combined.contains(it) }) {
            return FilteredNotificationDecision(
                allowed = false,
                redactedSummary = "[REDACTED_SENSITIVE_FINANCIAL_OR_OTP]",
                blockedReason = "SENSITIVE_OTP_OR_FINANCIAL_EXCLUDED",
            )
        }
        return FilteredNotificationDecision(
            allowed = true,
            redactedSummary = "${raw.title.take(48)} ($pkg)",
        )
    }
}
