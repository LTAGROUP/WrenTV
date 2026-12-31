package com.wrentv.tv.ui.screens

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import com.wrentv.tv.data.LayoutConfig
import com.wrentv.tv.data.LayoutEntry
import com.wrentv.tv.ui.Choice
import com.wrentv.tv.ui.ChoicePanel
import com.wrentv.tv.ui.ConfirmPanel
import com.wrentv.tv.ui.FormSection
import com.wrentv.tv.ui.ListRow
import com.wrentv.tv.ui.Loading
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.LocalNotices
import com.wrentv.tv.ui.PageCache
import com.wrentv.tv.ui.ReportScroll
import com.wrentv.tv.ui.Route
import com.wrentv.tv.ui.TopBarSpace
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.rememberFocus
import kotlinx.coroutines.launch
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Undo
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material.icons.rounded.RemoveCircleOutline
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import com.wrentv.tv.ui.Chip
import com.wrentv.tv.ui.EmptyState
import com.wrentv.tv.ui.Menu
import com.wrentv.tv.ui.MenuRow
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.menuAnchor
import com.wrentv.tv.ui.rememberMenu

/** The pages whose rows can be arranged. */
@Composable
fun LayoutsScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val pages = buildList {
        add("home" to "Home")
        if (state.canStream) {
            add("movies" to "Movies")
            add("shows" to "TV Shows")
        }
        state.libraries.forEach { add("library:${it.id}" to it.name) }
    }
    EditorColumn("Page layouts") {
        FormSection("Pages", "Choose the rows each page shows, and their order. Saved to your account, so it applies on every device.") {
            pages.forEachIndexed { i, (scope, title) ->
                ListRow(title, { nav.push(Route.LayoutEditor(scope, title)) }, Modifier.rememberFocus("layouts:$scope", default = i == 0), detail = if (scope.startsWith("library:")) "Library" else null)
            }
        }
    }
}

/**
 * One page's rows. Changes save as they're made, to the user's own layout.
 */
@Composable
fun LayoutEditorScreen(scope: String, title: String) {
    val state = LocalAppState.current
    val notices = LocalNotices.current
    var config by remember { mutableStateOf<LayoutConfig?>(null) }
    var error by remember { mutableStateOf<String?>(null) }

    suspend fun load() {
        try {
            config = state.api?.layoutConfig(scope, false)
            error = null
        } catch (e: Exception) {
            error = e.message
        }
    }
    LaunchedEffect(scope) { config = null; load() }

    fun save(entries: List<LayoutEntry>) {
        val before = config ?: return
        config = before.copy(entries = entries, custom = true)
        state.scope.launch {
            try {
                state.api?.setLayout(scope, false, entries)
                // The page reloads with the new rows next time it opens.
                PageCache.values.remove("layout:$scope")
                state.refreshTick++
            } catch (e: Exception) {
                config = before
                notices.show("Couldn’t save: ${e.message}")
            }
        }
    }

    fun move(e: LayoutEntry, by: Int) {
        val list = config?.entries?.toMutableList() ?: return
        val i = list.indexOfFirst { it.key == e.key }
        val j = i + by
        if (i < 0 || j !in list.indices) return
        list.add(j, list.removeAt(i))
        save(list)
    }

    fun reset() {
        state.scope.launch {
            try {
                state.api?.resetLayout(scope, false)
                PageCache.values.remove("layout:$scope")
                state.refreshTick++
                load()
            } catch (e: Exception) {
                notices.show("Couldn’t reset: ${e.message}")
            }
        }
    }

    val c = config
    val adding = rememberMenu()
    EditorColumn("$title layout", actions = {
        val have = c?.entries.orEmpty().map { it.key }.toSet()
        val options = c?.options.orEmpty().filter { it.key !in have }
        if (options.isNotEmpty()) {
            Chip("Add a row", false, { adding.open = true }, Modifier.menuAnchor(adding).rememberFocus("editor:add", default = true), icon = Icons.Rounded.Add)
            Menu(adding, minWidth = 280.dp) { options.forEach { o -> MenuRow(o.title, { adding.open = false; save(c?.entries.orEmpty() + o) }, detail = o.detail) } }
        }
        if (c?.custom == true) Chip("Use the default", false, ::reset, Modifier.rememberFocus("editor:reset"), icon = Icons.AutoMirrored.Rounded.Undo)
    }) {
        when {
            c == null && error != null -> EmptyState("Couldn’t load", error)
            c == null -> Loading()
            else -> FormSection("Rows", when {
                c.custom -> "Your own layout, on every device."
                c.hasDefault -> "Showing the server’s default. Changing anything makes it your own."
                else -> "Showing Wren TV’s built-in layout. Changing anything makes it your own."
            }, subtitle = "${c.entries.size}") {
                if (c.entries.isEmpty()) Words("No rows. Add one to fill the page.", 15.sp, Modifier.padding(14.dp), color = Wren.secondary)
                c.entries.forEachIndexed { i, e ->
                    // Keyed, so the remote moves with a row as it's moved.
                    key(e.key) {
                        Row(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 7.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Column(Modifier.weight(1f).alpha(if (e.hidden) 0.5f else 1f)) {
                                Words(e.title, 16.sp, weight = FontWeight.Medium, lines = 1)
                                e.detail?.takeIf { it.isNotEmpty() }?.let { Words(it, 13.5.sp, color = Wren.secondary, lines = 1) }
                            }
                            EditButton(Icons.Rounded.KeyboardArrowUp, "Move up", i > 0, Modifier.rememberFocus("editor:up:${e.key}")) { move(e, -1) }
                            EditButton(Icons.Rounded.KeyboardArrowDown, "Move down", i < c.entries.lastIndex, Modifier.rememberFocus("editor:down:${e.key}")) { move(e, 1) }
                            EditButton(if (e.hidden) Icons.Rounded.VisibilityOff else Icons.Rounded.Visibility, if (e.hidden) "Show" else "Hide", true, Modifier.rememberFocus("editor:hide:${e.key}")) {
                                save(c.entries.map { if (it.key == e.key) it.copy(hidden = !it.hidden) else it })
                            }
                            EditButton(Icons.Rounded.RemoveCircleOutline, "Remove", true, Modifier.rememberFocus("editor:remove:${e.key}")) { save(c.entries.filter { it.key != e.key }) }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun EditButton(icon: ImageVector, label: String, enabled: Boolean, modifier: Modifier, onClick: () -> Unit) {
    // Keeps the remote at either end of the list, where there's no further to go.
    Press({ if (enabled) onClick() }, modifier, label = label, ring = false, grow = 1.06f) { focused ->
        Box(Modifier.size(36.dp).background(if (focused) Wren.cream else Wren.cream.copy(alpha = 0.09f), CircleShape), contentAlignment = Alignment.Center) {
            Symbol(icon, 21.dp, (if (focused) Wren.ink else Wren.cream).copy(alpha = if (enabled) 1f else 0.35f))
        }
    }
}

@Composable
internal fun EditorColumn(title: String, actions: @Composable () -> Unit = {}, content: @Composable () -> Unit) {
    val list = rememberLazyListState()
    ReportScroll(list)
    LazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = PaddingValues(top = TopBarSpace, bottom = 48.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        item("header") {
            Row(Modifier.width(720.dp).padding(bottom = 18.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp)) {
                Words(title, 32.sp, Modifier.weight(1f), heading = true, lines = 1)
                actions()
            }
        }
        item("body") { Column(Modifier.width(720.dp)) { content() } }
    }
}
