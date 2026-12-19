package com.keben.app.core.design

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable

@Immutable
data class StableList<out T>(
    val items: List<T> = emptyList(),
) : List<T> by items

@Immutable
data class StableSet<out T>(
    val items: Set<T> = emptySet(),
) : Set<T> by items

@Immutable
data class StableMap<K, out V>(
    val entriesMap: Map<K, V> = emptyMap(),
) : Map<K, V> by entriesMap

@Immutable
data class LabeledValue(
    val label: String,
    val value: String,
)

@Stable
class StableStringDraftStore(
    private val backing: MutableMap<String, String>,
) {
    operator fun get(key: String): String? = backing[key]

    operator fun set(key: String, value: String) {
        backing[key] = value
    }

    fun remove(key: String): String? = backing.remove(key)

    fun entriesSnapshot(): Set<Map.Entry<String, String>> = backing.entries

    fun clear() {
        backing.clear()
    }
}
