package com.ajay.friday.devices

data class ContactCandidate(
    val contactId: String,
    val displayName: String,
    val phoneOrHandle: String,
    val contactUri: String,
)

sealed class ContactResolution {
    data class Resolved(val contact: ContactCandidate) : ContactResolution()
    data class NeedsDisambiguation(val candidates: List<ContactCandidate>, val prompt: String) : ContactResolution()
    data class NotFound(val query: String) : ContactResolution()
}

/**
 * Resolves drafted message recipients using URI picker preference and mandatory local
 * disambiguation when multiple contacts share the same name (P12-02). Never caches contacts permanently.
 */
class ContactActions {
    private val transientMatches = mutableListOf<ContactCandidate>()

    fun resolveDraftContact(query: String, localContacts: List<ContactCandidate>): ContactResolution {
        val needle = query.trim().lowercase()
        transientMatches.clear()
        if (needle.isEmpty()) return ContactResolution.NotFound(query)

        val matches = localContacts.filter {
            it.displayName.lowercase().contains(needle) || it.phoneOrHandle.contains(needle)
        }
        return when {
            matches.isEmpty() -> ContactResolution.NotFound(query)
            matches.size == 1 -> ContactResolution.Resolved(matches.first())
            else -> {
                transientMatches.addAll(matches)
                ContactResolution.NeedsDisambiguation(
                    candidates = matches,
                    prompt = "${matches.size} contacts match \"$query\". Choose exact recipient before drafting.",
                )
            }
        }
    }

    fun selectDisambiguated(contactId: String): ContactCandidate? =
        transientMatches.firstOrNull { it.contactId == contactId }

    fun purgeTransientCache() {
        transientMatches.clear()
    }
}
