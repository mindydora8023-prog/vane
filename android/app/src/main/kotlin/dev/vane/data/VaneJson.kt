package dev.vane.data

/**
 * Zero-dependency RFC 8259 JSON parser & builder shared by the :vpn process,
 * MainActivity UI, and pure-JVM unit tests (avoiding android.jar org.json stubs).
 */
sealed class JsonVal {
    fun asObjOrNull(): JsonObj? = this as? JsonObj
    fun asArrOrNull(): JsonArr? = this as? JsonArr
    fun asStringOrNull(): String? = (this as? JsonStr)?.value
    fun asLongOrNull(): Long? = when (this) {
        is JsonNum -> value.toLongOrNull() ?: value.toDoubleOrNull()?.toLong()
        is JsonStr -> value.toLongOrNull()
        else -> null
    }
    fun asIntOrNull(): Int? = asLongOrNull()?.toInt()
    fun asBoolOrNull(): Boolean? = when (this) {
        is JsonBool -> value
        is JsonStr -> value.lowercase().toBooleanStrictOrNull()
        else -> null
    }
}

object JsonNull : JsonVal()
data class JsonBool(val value: Boolean) : JsonVal()
data class JsonNum(val value: String) : JsonVal()
data class JsonStr(val value: String) : JsonVal()

data class JsonArr(val items: List<JsonVal>) : JsonVal() {
    val size: Int get() = items.size
    fun strings(): List<String> = items.mapNotNull { it.asStringOrNull() }
    fun objects(): List<JsonObj> = items.mapNotNull { it.asObjOrNull() }
}

data class JsonObj(val fields: Map<String, JsonVal>) : JsonVal() {
    fun str(key: String, default: String = ""): String = fields[key]?.asStringOrNull() ?: default
    fun strOrNull(key: String): String? = fields[key]?.asStringOrNull()
    fun bool(key: String, default: Boolean = false): Boolean = fields[key]?.asBoolOrNull() ?: default
    fun boolOrNull(key: String): Boolean? = fields[key]?.asBoolOrNull()
    fun long(key: String, default: Long = 0L): Long = fields[key]?.asLongOrNull() ?: default
    fun int(key: String, default: Int = 0): Int = fields[key]?.asIntOrNull() ?: default
    fun obj(key: String): JsonObj? = fields[key]?.asObjOrNull()
    fun arr(key: String): JsonArr? = fields[key]?.asArrOrNull()
    fun stringList(key: String): List<String> {
        val v = fields[key] ?: return emptyList()
        return when (v) {
            is JsonArr -> v.strings()
            is JsonStr -> listOf(v.value)
            else -> emptyList()
        }
    }
    fun stringMap(key: String): Map<String, String> {
        val o = obj(key) ?: return emptyMap()
        val out = LinkedHashMap<String, String>(o.fields.size)
        for ((k, v) in o.fields) {
            v.asStringOrNull()?.let { out[k] = it }
        }
        return out
    }
}

class JsonObjBuilder {
    private val map = LinkedHashMap<String, JsonVal>()
    fun put(key: String, value: String?) {
        map[key] = if (value == null) JsonNull else JsonStr(value)
    }
    fun put(key: String, value: Boolean?) {
        map[key] = if (value == null) JsonNull else JsonBool(value)
    }
    fun put(key: String, value: Int) {
        map[key] = JsonNum(value.toString())
    }
    fun put(key: String, value: Long) {
        map[key] = JsonNum(value.toString())
    }
    fun put(key: String, value: JsonVal) {
        map[key] = value
    }
    fun putStrings(key: String, values: List<String>) {
        map[key] = JsonArr(values.map { JsonStr(it) })
    }
    fun build(): JsonObj = JsonObj(map)
}

fun buildJsonObj(block: JsonObjBuilder.() -> Unit): String {
    val b = JsonObjBuilder()
    b.block()
    return VaneJson.stringify(b.build())
}

fun buildJsonObjVal(block: JsonObjBuilder.() -> Unit): JsonObj {
    val b = JsonObjBuilder()
    b.block()
    return b.build()
}

object VaneJson {
    fun parseObj(raw: String): JsonObj {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return JsonObj(emptyMap())
        return (parse(trimmed) as? JsonObj) ?: JsonObj(emptyMap())
    }

    fun parse(raw: String): JsonVal {
        val p = Parser(raw)
        val v = p.readValue()
        p.skipWs()
        return v
    }

    fun stringify(v: JsonVal): String {
        val sb = StringBuilder()
        writeVal(sb, v)
        return sb.toString()
    }

    private fun writeVal(sb: StringBuilder, v: JsonVal) {
        when (v) {
            is JsonNull -> sb.append("null")
            is JsonBool -> sb.append(if (v.value) "true" else "false")
            is JsonNum -> sb.append(v.value)
            is JsonStr -> escapeString(sb, v.value)
            is JsonArr -> {
                sb.append('[')
                v.items.forEachIndexed { idx, item ->
                    if (idx > 0) sb.append(',')
                    writeVal(sb, item)
                }
                sb.append(']')
            }
            is JsonObj -> {
                sb.append('{')
                var first = true
                for ((k, item) in v.fields) {
                    if (!first) sb.append(',')
                    first = false
                    escapeString(sb, k)
                    sb.append(':')
                    writeVal(sb, item)
                }
                sb.append('}')
            }
        }
    }

    fun escapeString(sb: StringBuilder, s: String) {
        sb.append('"')
        for (ch in s) {
            when (ch) {
                '"' -> sb.append("\\\"")
                '\\' -> sb.append("\\\\")
                '\b' -> sb.append("\\b")
                '\u000C' -> sb.append("\\f")
                '\n' -> sb.append("\\n")
                '\r' -> sb.append("\\r")
                '\t' -> sb.append("\\t")
                else -> {
                    if (ch.code < 0x20) {
                        sb.append("\\u")
                        sb.append(ch.code.toString(16).padStart(4, '0'))
                    } else {
                        sb.append(ch)
                    }
                }
            }
        }
        sb.append('"')
    }

    private class Parser(private val src: String) {
        private var pos = 0

        fun skipWs() {
            while (pos < src.length) {
                val c = src[pos]
                if (c == ' ' || c == '\t' || c == '\r' || c == '\n') pos++ else break
            }
        }

        fun readValue(): JsonVal {
            skipWs()
            if (pos >= src.length) return JsonNull
            return when (val c = src[pos]) {
                '{' -> readObj()
                '[' -> readArr()
                '"' -> JsonStr(readStr())
                't' -> {
                    expect("true")
                    JsonBool(true)
                }
                'f' -> {
                    expect("false")
                    JsonBool(false)
                }
                'n' -> {
                    expect("null")
                    JsonNull
                }
                '-', in '0'..'9' -> readNum()
                else -> throw IllegalArgumentException("Unexpected JSON char '$c' at $pos")
            }
        }

        private fun expect(lit: String) {
            if (!src.regionMatches(pos, lit, 0, lit.length)) {
                throw IllegalArgumentException("Expected '$lit' at $pos")
            }
            pos += lit.length
        }

        private fun readObj(): JsonObj {
            pos++ // '{'
            skipWs()
            if (pos < src.length && src[pos] == '}') {
                pos++
                return JsonObj(emptyMap())
            }
            val map = LinkedHashMap<String, JsonVal>()
            while (pos < src.length) {
                skipWs()
                if (pos >= src.length || src[pos] != '"') {
                    throw IllegalArgumentException("Expected object key string at $pos")
                }
                val key = readStr()
                skipWs()
                if (pos >= src.length || src[pos] != ':') {
                    throw IllegalArgumentException("Expected ':' at $pos")
                }
                pos++
                val value = readValue()
                map[key] = value
                skipWs()
                if (pos < src.length && src[pos] == ',') {
                    pos++
                    continue
                }
                if (pos < src.length && src[pos] == '}') {
                    pos++
                    break
                }
                throw IllegalArgumentException("Expected ',' or '}' at $pos")
            }
            return JsonObj(map)
        }

        private fun readArr(): JsonArr {
            pos++ // '['
            skipWs()
            if (pos < src.length && src[pos] == ']') {
                pos++
                return JsonArr(emptyList())
            }
            val list = ArrayList<JsonVal>()
            while (pos < src.length) {
                list.add(readValue())
                skipWs()
                if (pos < src.length && src[pos] == ',') {
                    pos++
                    continue
                }
                if (pos < src.length && src[pos] == ']') {
                    pos++
                    break
                }
                throw IllegalArgumentException("Expected ',' or ']' at $pos")
            }
            return JsonArr(list)
        }

        private fun readStr(): String {
            pos++ // '"'
            val sb = StringBuilder()
            while (pos < src.length) {
                val c = src[pos++]
                if (c == '"') return sb.toString()
                if (c == '\\') {
                    if (pos >= src.length) throw IllegalArgumentException("Unterminated escape")
                    when (val esc = src[pos++]) {
                        '"', '\\', '/' -> sb.append(esc)
                        'b' -> sb.append('\b')
                        'f' -> sb.append('\u000C')
                        'n' -> sb.append('\n')
                        'r' -> sb.append('\r')
                        't' -> sb.append('\t')
                        'u' -> {
                            if (pos + 4 > src.length) throw IllegalArgumentException("Bad \\u escape")
                            val hex = src.substring(pos, pos + 4)
                            pos += 4
                            sb.append(hex.toInt(16).toChar())
                        }
                        else -> sb.append(esc)
                    }
                } else {
                    sb.append(c)
                }
            }
            throw IllegalArgumentException("Unterminated JSON string")
        }

        private fun readNum(): JsonNum {
            val start = pos
            if (src[pos] == '-') pos++
            while (pos < src.length && src[pos] in '0'..'9') pos++
            if (pos < src.length && src[pos] == '.') {
                pos++
                while (pos < src.length && src[pos] in '0'..'9') pos++
            }
            if (pos < src.length && (src[pos] == 'e' || src[pos] == 'E')) {
                pos++
                if (pos < src.length && (src[pos] == '+' || src[pos] == '-')) pos++
                while (pos < src.length && src[pos] in '0'..'9') pos++
            }
            return JsonNum(src.substring(start, pos))
        }
    }
}
