package com.wrentv.phone.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.FoundCatalog
import com.wrentv.tv.data.MyCatalog
import com.wrentv.tv.data.MyCatalogs
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.EmberSwitch
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenField
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/** The viewer's own catalogs: what they've added, and adding more from an addon, a list site or a linked account. */
@Composable
fun MyCatalogsScreen() {
    val state = LocalAppState.current
    val notices = LocalNotices.current
    val keyboard = LocalSoftwareKeyboardController.current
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
                notices.show(e.message)
            }
        }
    }
    fun find() {
        keyboard?.hide()
        state.scope.launch { catalogs.find(address, state.api) }
    }
    val found: @Composable (FoundCatalog, Boolean) -> Unit = { f, line ->
        CardRow(f.name, f.about, line = line) {
            if (f.added == true) Words("Added", 14.sp, weight = FontWeight.SemiBold, color = Wren.secondary, lines = 1)
            else Capsule("Add", { act { catalogs.add(f, state.api) } }, Modifier.semantics { contentDescription = "Add ${f.name}" }, enabled = f.id !in catalogs.adding, height = 36.dp)
        }
    }

    Page("My catalogs") {
        val list = catalogs.list
        if (list == null) {
            if (catalogs.error != null) EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", catalogs.error) else Loading()
            return@Page
        }
        SettingsList {
            item {
                RowCard(title = "Yours", note = if (list.isEmpty()) null else MyCatalogs.HOME_NOTE) {
                    list.forEachIndexed { i, c ->
                        CardRow(c.name, c.detail, line = i > 0) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Press({ act { catalogs.set(c, state.api, home = !c.showOnHome) } }, label = "Show ${c.name} on Home", ring = false) { EmberSwitch(c.showOnHome) }
                                MenuButton(210.dp, menu = {
                                    MenuRow("Rename", { renaming = c }, icon = Icons.Rounded.Edit)
                                    MenuRow("Refresh", { act { catalogs.refresh(c, state.api) } }, icon = Icons.Rounded.Refresh)
                                    MenuRow("Remove", { removing = c }, icon = Icons.Rounded.DeleteOutline, danger = true)
                                }) { open -> RoundButton(Icons.Rounded.MoreVert, "More for ${c.name}", open, filled = false) }
                            }
                        }
                    }
                    if (list.isEmpty()) CardRow("None yet", MyCatalogs.EMPTY)
                }
            }
            item {
                RowCard(title = "Add from an address", note = MyCatalogs.ABOUT) {
                    Row(Modifier.fillMaxWidth().heightIn(min = 54.dp).padding(horizontal = 16.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        PlainField(address, { address = it }, "https://…", Modifier.weight(1f), type = KeyboardType.Uri, onDone = ::find)
                        Capsule(if (catalogs.finding) "Finding…" else "Find", ::find, enabled = address.isNotBlank() && !catalogs.finding, height = 36.dp)
                    }
                    catalogs.note?.let { Words(it, 14.sp, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp), color = Wren.bad) }
                    catalogs.found.forEach { found(it, true) }
                }
            }
            catalogs.accounts.forEach { a ->
                item(a.tracker) {
                    RowCard(title = "From ${a.label}") {
                        a.lists.forEachIndexed { i, f -> found(f, i > 0) }
                        if (a.lists.isEmpty()) CardRow("No lists yet", a.error?.takeIf { it.isNotEmpty() } ?: "Lists you make on ${a.label} show up here.")
                    }
                }
            }
        }
    }
    renaming?.let { c -> RenameSheet(c.name, { renaming = null }) { n -> act { catalogs.set(c, state.api, name = n) } } }
    removing?.let { c -> AskSheet("Remove ${c.name}?", MyCatalogs.REMOVING, "Remove", { removing = null }) { act { catalogs.remove(c, state.api) } } }
}

@Composable
private fun RenameSheet(was: String, close: () -> Unit, save: (String) -> Unit) = Sheet(close, "Rename catalog", whole = true) {
    var name by remember { mutableStateOf(was) }
    fun done() { name.trim().takeIf { it.isNotEmpty() }?.let { save(it); close() } }
    WrenField(name, { name = it }, "Name", Modifier.fillMaxWidth().padding(horizontal = 10.dp), big = false, align = TextAlign.Start, onDone = ::done)
    Capsule("Save", ::done, Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 14.dp).imePadding(), primary = true, enabled = name.isNotBlank(), wide = true, height = 50.dp)
}
