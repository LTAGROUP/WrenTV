package com.wrentv.phone.ui

import android.text.format.DateUtils
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.rounded.ArrowCircleDown
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import coil3.request.CachePolicy
import coil3.request.ImageRequest
import com.wrentv.tv.data.AccountServer
import com.wrentv.tv.data.ServerInvite
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.Lockup
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenSpinner
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import java.time.OffsetDateTime

/**
 * Signing in: a Wren TV account first, which finds its servers on its own;
 * a server's address for the ones with their own usernames.
 */
@Composable
fun ConnectScreen() {
    val state = LocalAppState.current
    val uri = LocalUriHandler.current
    var byAddress by rememberSaveable { mutableStateOf(state.serverUrl != null && state.account == null) }
    // Signing in to an account server with a local username instead.
    var useUsername by rememberSaveable { mutableStateOf(false) }
    var changing by remember { mutableStateOf(false) }
    var offline by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }

    var creating by rememberSaveable { mutableStateOf(false) }
    var name by rememberSaveable { mutableStateOf("") }
    var email by rememberSaveable { mutableStateOf("") }
    var username by rememberSaveable { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var address by rememberSaveable { mutableStateOf(state.serverUrl?.toString()?.trimEnd('/').orEmpty()) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var note by remember { mutableStateOf<String?>(null) }
    var opening by remember { mutableStateOf<String?>(null) }

    if (offline) {
        BackHandler { offline = false }
        Column(Modifier.fillMaxSize().background(Wren.background)) {
            Box(Modifier.weight(1f)) { DownloadsScreen() }
            Box(Modifier.fillMaxWidth().padding(12.dp).systemBarsPadding(), contentAlignment = Alignment.Center) { Capsule("Back to sign in", { offline = false }) }
        }
        return
    }

    // In the app's scope: signing in takes this page away.
    fun run(failed: String, act: suspend () -> Unit) {
        busy = true
        error = null
        note = null
        state.scope.launch {
            try { act() } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message ?: failed }
            busy = false
        }
    }
    val server = state.server
    val connected = byAddress && server != null && state.serverUrl != null && !changing
    fun accountSignIn() {
        if (busy || email.isBlank() || password.isEmpty() || creating && name.isBlank()) return
        run("Sign-in failed") {
            val n = if (creating) name.trim() else null
            // Signed in through a server typed in by address, or straight to the account.
            val ok = if (connected) state.accountSignIn(email.trim(), password, n) else state.signInToAccount(email.trim(), password, n)
            if (!ok) { note = "Check your email to confirm your account, then sign in."; creating = false }
            password = ""
        }
    }
    fun signIn() { if (!busy && username.isNotEmpty() && password.isNotEmpty()) run("Sign-in failed") { state.login(username.trim(), password, server?.needsOwner == true) } }
    fun connect() { if (!busy && address.isNotBlank()) run("Couldn’t reach the server") { state.connect(address.trim()); changing = false } }

    val account: @Composable ColumnScope.() -> Unit = {
        LoginHeading(if (creating) "Create your account" else "Sign in to Wren TV", if (creating) "One account works on every device." else "Your servers connect by themselves.")
        if (creating) LoginField("Name", name, { name = it }, content = ContentType.PersonFullName, words = true)
        LoginField("Email", email, { email = it }, KeyboardType.Email, content = ContentType.EmailAddress + ContentType.Username)
        LoginField("Password", password, { password = it }, secret = true, content = if (creating) ContentType.NewPassword else ContentType.Password, submit = ::accountSignIn)
        Main(if (creating) "Create account" else "Sign in", busy, email.isNotBlank() && password.isNotEmpty() && (!creating || name.isNotBlank()), ::accountSignIn)
        note?.let { LoginNote(it) }
        QuietLink(if (creating) "Already have an account? Sign in" else "Create an account", color = Wren.emberText) { creating = !creating; error = null; note = null }
    }

    Box(Modifier.fillMaxSize().background(Wren.background)) {
        PosterWall()
        BoxWithConstraints(Modifier.fillMaxSize().systemBarsPadding().imePadding()) {
            val compact = metrics().compact
            Column(
                Modifier.fillMaxSize().verticalScroll(rememberScrollState()).heightIn(min = maxHeight).padding(horizontal = 24.dp).padding(top = 40.dp, bottom = 24.dp),
                horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = if (compact) Arrangement.Bottom else Arrangement.Center,
            ) {
                Lockup(38.dp, Modifier.padding(bottom = 26.dp))
                Column(Modifier.widthIn(max = 400.dp).fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(11.dp)) {
                    when {
                        state.account != null && !byAddress && state.accessIssue != null && server != null -> AccessIssue(state.accessIssue!!, busy) { run("Couldn’t check") { state.retryAccess() } }
                        state.account != null && !byAddress -> {
                            LoginHeading("Choose a server", "You can switch later from your profile.")
                            val servers = state.accountServers
                            if (servers != null) {
                                if (servers.isEmpty() && state.accountInvites.isEmpty()) LoginNote("No servers yet. Install Wren TV on a computer and claim it with this account, or ask a server’s owner to share it with ${state.accountEmail ?: "this email"}.")
                                servers.forEach { s ->
                                    ServerRow(s, s.owner_id == state.account?.userId, opening == s.id, opening == null) {
                                        opening = s.id
                                        error = null
                                        state.scope.launch {
                                            try { state.open(s) } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message ?: "Couldn’t connect" }
                                            opening = null
                                        }
                                    }
                                }
                            } else if (state.accountServersError != null) LoginNote(state.accountServersError!!, Wren.bad)
                            else Box(Modifier.padding(vertical = 18.dp)) { WrenSpinner() }
                            InviteList()
                            state.accessIssue?.let { LoginNote(it) }
                            Capsule("Refresh", { state.scope.launch { state.loadAccountServers() } }, Modifier.padding(top = 6.dp), icon = Icons.Rounded.Refresh)
                        }
                        !byAddress -> account()
                        !connected -> {
                            BackHandler { if (changing) changing = false else byAddress = false; error = null }
                            LoginHeading("Connect to a server", "Type its address on your network, or the one its owner gave you.")
                            LoginField("192.168.1.10:32500", address, { address = it }, KeyboardType.Uri, submit = ::connect)
                            Main("Connect", busy, address.isNotBlank(), ::connect)
                        }
                        else -> {
                            BackHandler { changing = true }
                            Row(Modifier.padding(bottom = 8.dp).fillMaxWidth().loginCard().heightIn(min = 52.dp).padding(start = 16.dp, end = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                Symbol(Icons.Outlined.Dns, 20.dp, Wren.emberText)
                                Words(server!!.name.ifEmpty { "Wren TV server" }, 15.sp, Modifier.weight(1f), weight = FontWeight.SemiBold, lines = 1)
                                Capsule("Change", { changing = true; error = null }, height = 36.dp)
                            }
                            val issue = state.accessIssue
                            if (issue != null) AccessIssue(issue, busy) { run("Couldn’t check") { state.retryAccess() } }
                            else if (server!!.usesAccounts && !useUsername) account()
                            else {
                                if (server.needsOwner) LoginHeading("Create the owner account", "Whoever has it runs this server.")
                                else LoginHeading("Sign in", if (server.usesAccounts) "With the username the server’s admin gave you." else null)
                                LoginField("Username", username, { username = it }, content = if (server.needsOwner) ContentType.NewUsername else ContentType.Username)
                                LoginField("Password", password, { password = it }, secret = true, content = if (server.needsOwner) ContentType.NewPassword else ContentType.Password, submit = ::signIn)
                                Main(if (server.needsOwner) "Create account" else "Sign in", busy, username.isNotEmpty() && password.isNotEmpty(), ::signIn)
                            }
                        }
                    }
                    error?.let { LoginNote(it, Wren.bad) }
                }
                // What else can be done from here, under the step itself.
                Column(Modifier.padding(top = 22.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    fun go(f: () -> Unit) { f(); error = null; note = null }
                    when {
                        state.account != null && !byAddress -> {
                            QuietLink("Connect by address instead") { go { byAddress = true; changing = true } }
                            QuietLink("Sign out") { state.signOut() }
                            QuietLink("Delete account") { deleting = true }
                        }
                        !byAddress -> QuietLink("Connect to a server by address", Icons.Outlined.Dns) { go { byAddress = true } }
                        !connected -> QuietLink(if (state.account != null) "Back to your servers" else "Sign in with a Wren TV account instead") { go { byAddress = false; changing = false } }
                        server!!.usesAccounts && state.accessIssue == null ->
                            if (useUsername) QuietLink("Sign in with a Wren TV account instead") { go { useUsername = false } }
                            else if (server.localAccounts == true) QuietLink("Have a username for this server? Sign in with it") { go { useUsername = true } }
                    }
                    // Downloads play offline, so they're reachable before connecting.
                    if (state.downloads.items.isNotEmpty()) QuietLink("Watch downloads", Icons.Rounded.ArrowCircleDown) { offline = true }
                }
            }
        }
    }
    if (deleting) DeleteAccountSheet { deleting = false }
}

@Composable
private fun ColumnScope.AccessIssue(issue: String, busy: Boolean, check: () -> Unit) {
    val state = LocalAppState.current
    val uri = LocalUriHandler.current
    LoginHeading("Not quite there", state.accountEmail)
    LoginNote(issue)
    InviteList()
    Main("Check again", busy, true, check)
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        if (state.server?.setupRequired == true) state.serverUrl?.let { u -> Capsule("Open in browser", { runCatching { uri.openUri(u.toString()) } }, height = 38.dp) }
        Capsule("Sign out", { state.signOut() }, height = 38.dp)
    }
}

@Composable
private fun LoginHeading(title: String, detail: String? = null) {
    Column(Modifier.padding(bottom = 10.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Words(title, 27.sp, Modifier.semantics { heading() }, heading = true, align = TextAlign.Center)
        if (!detail.isNullOrEmpty()) Words(detail, 15.sp, color = Wren.secondary, align = TextAlign.Center)
    }
}

@Composable
private fun LoginNote(text: String, color: Color = Wren.secondary) = Words(text, 13.5.sp, color = color, align = TextAlign.Center)

/** The step's one main action, across the page. */
@Composable
private fun Main(title: String, busy: Boolean, enabled: Boolean, onClick: () -> Unit) =
    Capsule(if (busy) "One moment…" else title, onClick, Modifier.padding(top = 3.dp).fillMaxWidth(), primary = true, enabled = enabled && !busy, wide = true, height = 50.dp)

@Composable
private fun QuietLink(text: String, icon: ImageVector? = null, color: Color = Wren.secondary, onClick: () -> Unit) {
    Press(onClick, ring = false) {
        Row(Modifier.padding(horizontal = 14.dp, vertical = 11.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (icon != null) Symbol(icon, 19.dp, color)
            Words(text, 15.sp, weight = FontWeight.Medium, color = color, align = TextAlign.Center)
        }
    }
}

private fun Modifier.loginCard() = RoundedCornerShape(14.dp).let { clip(it).background(Wren.surfaceHigh.copy(alpha = 0.92f)).border(1.dp, Color.White.copy(alpha = 0.09f), it) }

@Composable
private fun ServerRow(s: AccountServer, mine: Boolean, opening: Boolean, enabled: Boolean, onClick: () -> Unit) {
    val whose = if (mine) "Yours" else "Shared with you"
    val seen = runCatching { OffsetDateTime.parse(s.last_seen_at).toInstant().toEpochMilli() }.getOrNull()
    Press(onClick, Modifier.fillMaxWidth(), RoundedCornerShape(14.dp), enabled = enabled || opening, ring = false) {
        Row(Modifier.fillMaxWidth().loginCard().padding(horizontal = 16.dp, vertical = 13.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(13.dp)) {
            Symbol(Icons.Outlined.Dns, 22.dp, Wren.emberText)
            Column(Modifier.weight(1f)) {
                Words(s.name, 16.sp, weight = FontWeight.SemiBold, lines = 1)
                Words(whose + if (s.online) " · online" else if (seen == null) " · never online" else " · seen ${DateUtils.getRelativeTimeSpanString(seen).toString().replaceFirstChar { it.lowercase() }}", 13.sp, color = Wren.secondary, lines = 1)
            }
            if (opening) WrenSpinner(size = 20.dp) else Symbol(Icons.Rounded.ChevronRight, 22.dp, Wren.secondary)
        }
    }
}

/** Servers other people want to share with the account. Nothing is added until an invite is accepted. */
@Composable
private fun InviteList() {
    val state = LocalAppState.current
    var answering by remember { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    fun answer(i: ServerInvite, accept: Boolean) {
        answering = i.id
        error = null
        // The app's own scope: accepting can open the server, and this page goes with it.
        state.scope.launch {
            try { state.answer(i, accept) } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message ?: "Couldn’t answer the invite" }
            answering = null
        }
    }
    state.accountInvites.forEach { i ->
        Column(Modifier.fillMaxWidth().loginCard().padding(16.dp)) {
            Words("${i.from} wants to share a server", 13.sp, color = Wren.secondary)
            Words(i.server_name, 16.sp, Modifier.padding(top = 2.dp), weight = FontWeight.SemiBold)
            Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Capsule(if (answering == i.id) "One moment…" else "Accept", { answer(i, true) }, primary = true, enabled = answering == null, height = 40.dp)
                Capsule("Decline", { answer(i, false) }, enabled = answering == null, height = 40.dp)
            }
        }
    }
    if (state.accountInvites.isNotEmpty()) LoginNote("Only accept servers from people you know.")
    error?.let { LoginNote(it, Wren.bad) }
}

/** A line to type in, the height of the button under it. */
@Composable
private fun LoginField(
    hint: String, value: String, onValue: (String) -> Unit, keyboard: KeyboardType = KeyboardType.Text, secret: Boolean = false, content: ContentType? = null,
    words: Boolean = false, submit: (() -> Unit)? = null,
) {
    var focused by remember { mutableStateOf(false) }
    val shape = RoundedCornerShape(12.dp)
    BasicTextField(
        value, onValue, Modifier.fillMaxWidth().onFocusChanged { focused = it.isFocused }.semantics { contentDescription = hint; if (content != null) contentType = content },
        singleLine = true, textStyle = TextStyle(color = Wren.cream, fontSize = 16.sp), cursorBrush = SolidColor(Wren.ember),
        visualTransformation = if (secret) PasswordVisualTransformation() else VisualTransformation.None,
        keyboardOptions = KeyboardOptions(if (words) KeyboardCapitalization.Words else KeyboardCapitalization.None, false, if (secret) KeyboardType.Password else keyboard, if (submit != null) ImeAction.Go else ImeAction.Next),
        keyboardActions = if (submit != null) KeyboardActions { submit() } else KeyboardActions.Default,
        decorationBox = { inside ->
            Box(Modifier.height(50.dp).background(Wren.surfaceHigh.copy(alpha = 0.92f), shape).border(1.dp, if (focused) Wren.ember else Color.White.copy(alpha = 0.12f), shape).padding(horizontal = 16.dp), contentAlignment = Alignment.CenterStart) {
                if (value.isEmpty()) Words(hint, 16.sp, color = Wren.secondary, lines = 1)
                inside()
            }
        },
    )
}

/** Posters this device has already shown, tilted behind the page. Before there are any, the mark's own warmth. */
@Composable
private fun PosterWall() {
    val state = LocalAppState.current
    val context = LocalContext.current
    val across = if (metrics().compact) 4 else 8
    val urls = remember { state.store.string("posterWall", "").split("\n").filter { it.isNotEmpty() } }
    if (urls.size < across * 2) return Box(Modifier.fillMaxSize().drawBehind {
        drawRect(Brush.radialGradient(listOf(Wren.ember.copy(alpha = 0.24f), Color.Transparent), Offset(size.width / 2, -size.height * 0.1f), maxOf(size.width, 560.dp.toPx())))
    })
    BoxWithConstraints(Modifier.fillMaxSize().clip(RoundedCornerShape(0.dp))) {
        val whole = maxWidth + 80.dp
        val width = whole / across - 8.dp
        Column(Modifier.requiredWidth(whole).wrapContentHeight(Alignment.Top, unbounded = true).offset(y = (-60).dp).rotate(-7f).alpha(0.5f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            repeat(4) { r ->
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    repeat(across) { i ->
                        // Only what's saved: the server may be out of reach, or someone else's by now.
                        val url = urls[(r * across + i) % urls.size]
                        val req = remember(url) { ImageRequest.Builder(context).data(url).networkCachePolicy(CachePolicy.DISABLED).build() }
                        AsyncImage(req, null, Modifier.size(width, width * 1.5f).clip(RoundedCornerShape(8.dp)).background(Wren.surface), contentScale = ContentScale.Crop)
                    }
                }
            }
        }
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to Wren.background.copy(alpha = 0.25f), 0.58f to Wren.background)))
    }
}
