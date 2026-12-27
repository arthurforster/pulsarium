package io.github.arthurforster.pulsarium

/** What happened, for the search for errors. It can be sent to others, so it leaves out everything private. */
class Report {
    private val lines = ArrayDeque<String>()

    fun add(line: String) {
        val clean = clean(line)
        if (clean == lines.lastOrNull()) {
            return
        }
        if (lines.size == MAX_LINES) {
            lines.removeFirst()
        }
        lines += clean
    }

    override fun toString() = lines.joinToString("\n")

    companion object {
        private const val MAX_LINES = 200
        private const val MAX_LENGTH = 300
        private val PRIVATE = listOf(
            Regex("""[?#;][^\s'")]*""") to "?…", // parameters
            Regex("""[^\s'"/:=]+(@|%40)[^\s'"/]+""") to "…", // addresses
            // Keys, IDs and phone numbers. Names of files and functions have no long mix with digits.
            Regex("""(?=[\w%+=*-]*\d)[\w%+=*-]{16,}|\+?\d[\d ]{7,}\d""") to "…",
        )

        fun clean(line: String): String {
            val clean = PRIVATE.fold(line) { text, (pattern, replacement) -> pattern.replace(text, replacement) }
            return if (clean.length > MAX_LENGTH) clean.take(MAX_LENGTH) + "…" else clean
        }
    }
}
