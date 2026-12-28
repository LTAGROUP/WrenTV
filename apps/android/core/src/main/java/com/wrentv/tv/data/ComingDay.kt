package com.wrentv.tv.data

import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.util.Locale

/** A date that hasn't come yet: "Today", "Tomorrow", "Dec 31", "Mar 5, 2027". Null once it has passed. */
fun comingDay(day: String?, today: LocalDate = LocalDate.now()): String? {
    val d = runCatching { LocalDate.parse(day.orEmpty().take(10)) }.getOrNull() ?: return null
    return when {
        d.isBefore(today) -> null
        d == today -> "Today"
        d == today.plusDays(1) -> "Tomorrow"
        else -> d.format(DateTimeFormatter.ofPattern(if (d.year == today.year) "MMM d" else "MMM d, yyyy", Locale.getDefault()))
    }
}
