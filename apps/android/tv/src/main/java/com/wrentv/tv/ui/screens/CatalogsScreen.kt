package com.wrentv.tv.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.FoundCatalog
import com.wrentv.tv.data.MyCatalog
import com.wrentv.tv.data.MyCatalogs
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.ConfirmPanel
import com.wrentv.tv.ui.EmptyState
import com.wrentv.tv.ui.FormSection
import com.wrentv.tv.ui.ListRow
import com.wrentv.tv.ui.Loading
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNotices
import com.wrentv.tv.ui.Menu
import com.wrentv.tv.ui.MenuDivider
import com.wrentv.tv.ui.MenuRow
import com.wrentv.tv.ui.Panel
import com.wrentv.tv.ui.TvTextField
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.menuAnchor
import com.wrentv.tv.ui.rememberFocus
import com.wrentv.tv.ui.rememberMenu
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.android.awaitFrame
import kotlinx.coroutines.launch

/** The viewer's own catalogs: what they've added, and adding more from an addon, a list site or a linked account. */
@Composable
fun MyCatalogsScreen() {
    val state = LocalAppState.current
    val notices = LocalNotices.current
    val catalogs = remember { MyCatalogs() }
    var address by remember { mutableStateOf("") }
    var renaming by remember { mutableStateOf<MyCatalog?>(null) }
    var removing by remember { mutableStateOf<MyCatalog?>(null) }
    LaunchedEffect(catalogs.tick, state.api) { catalogs.watch(state.api) }

    /** Does it, says when it can't, and lets Home know its rows changed. */
    fun act(f: suspend () -> Unit) {
        state.scope.launch {
            try {
                f()
                state.refreshTick++
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                notices.show(e.message ?: "That didn’t work")
            }
        }
    }
    fun find() { state.scope.launch { catalogs.find(address, state.api) } }
    val found: @Composable (FoundCatalog, String) -> Unit = { f, where ->
        val added = f.added == true
        ListRow(f.name, { if (!added) act { catalogs.add(f, state.api) } }, Modifier.rememberFocus("catalogs:$where:${f.id}"), detail = f.about,
            value = if (added) "Added" else if (f.id in catalogs.adding) "Adding…" else "Add")
    }

    EditorColumn("My catalogs") {
        val list = catalogs.list
        when {
            list != null -> {
                FormSection("Yours", if (list.isEmpty()) null else MyCatalogs.HOME_NOTE) {
                    list.forEachIndexed { i, c ->
                        val m = rememberMenu()
                        ListRow(c.name, { m.open = true }, Modifier.menuAnchor(m).rememberFocus("catalogs:${c.id}", default = i == 0), detail = c.detail, value = if (c.showOnHome) "On Home" else "Off Home")
                        Menu(m, minWidth = 260.dp) {
                            MenuRow("Show on Home", { m.open = false; act { catalogs.set(c, state.api, home = !c.showOnHome) } }, selected = c.showOnHome, first = true)
                            MenuDivider()
                            MenuRow("Rename", { m.open = false; renaming = c }, icon = Icons.Rounded.Edit)
                            MenuRow("Refresh", { m.open = false; act { catalogs.refresh(c, state.api) } }, icon = Icons.Rounded.Refresh)
                            MenuRow("Remove", { m.open = false; removing = c }, icon = Icons.Rounded.DeleteOutline, danger = true)
                        }
                    }
                    if (list.isEmpty()) Words("None yet. ${MyCatalogs.EMPTY}", 15.sp, Modifier.padding(14.dp), color = Wren.secondary)
                }
                FormSection("Add from an address", MyCatalogs.ABOUT) {
                    Row(Modifier.fillMaxWidth().padding(10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                        TvTextField(address, { address = it }, "", Modifier.rememberFocus("catalogs:address", default = list.isEmpty()), placeholder = "https://…", keyboard = KeyboardType.Uri, onDone = ::find, width = 540.dp)
                        Capsule(if (catalogs.finding) "Finding…" else "Find", ::find, Modifier.rememberFocus("catalogs:find"), icon = Icons.Rounded.Search)
                    }
                    catalogs.note?.let { Words(it, 14.sp, Modifier.padding(horizontal = 14.dp, vertical = 8.dp), color = Wren.bad) }
                    catalogs.found.forEach { found(it, "found") }
                }
                catalogs.accounts.forEach { a ->
                    FormSection("From ${a.label}") {
                        a.lists.forEach { found(it, a.tracker) }
                        if (a.lists.isEmpty()) Words(a.error?.takeIf { it.isNotEmpty() } ?: "No lists yet. Lists you make on ${a.label} show up here.", 15.sp, Modifier.padding(14.dp), color = Wren.secondary)
                    }
                }
            }
            catalogs.error != null -> EmptyState("Couldn’t load", catalogs.error, icon = Icons.Rounded.WifiOff)
            else -> Box(Modifier.fillMaxWidth().height(300.dp), contentAlignment = Alignment.Center) { Loading() }
        }
    }
    renaming?.let { c -> RenamePanel(c.name, { renaming = null }) { n -> act { catalogs.set(c, state.api, name = n) } } }
    removing?.let { c -> ConfirmPanel("Remove ${c.name}?", MyCatalogs.REMOVING, "Remove", { removing = null }, destructive = true) { act { catalogs.remove(c, state.api) } } }
}

@Composable
private fun RenamePanel(was: String, close: () -> Unit, save: (String) -> Unit) = Panel(close, "Rename catalog") {
    var name by remember { mutableStateOf(was) }
    val field = remember { FocusRequester() }
    LaunchedEffect(Unit) { awaitFrame(); runCatching { field.requestFocus() } }
    TvTextField(name, { name = it }, "", Modifier.focusRequester(field), placeholder = "Name", width = 512.dp)
    Spacer(Modifier.height(20.dp))
    Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        Capsule("Cancel", close)
        Capsule("Save", { name.trim().takeIf { it.isNotEmpty() }?.let { save(it); close() } }, primary = true, enabled = name.isNotBlank())
    }
}
