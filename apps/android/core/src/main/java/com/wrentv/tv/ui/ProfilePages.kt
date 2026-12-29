@file:OptIn(ExperimentalLayoutApi::class)

package com.wrentv.tv.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.rounded.Casino
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.WarningAmber
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.Client
import com.wrentv.tv.data.KidsRatings
import com.wrentv.tv.data.Monsters
import com.wrentv.tv.data.Profile
import com.wrentv.tv.data.ProfileChange
import com.wrentv.tv.data.ProfilePage
import com.wrentv.tv.data.WrenTVException
import com.wrentv.tv.data.deleteProfile
import com.wrentv.tv.data.enterWaitingProfile
import com.wrentv.tv.data.hexColor
import com.wrentv.tv.data.openProfile
import com.wrentv.tv.data.profile
import com.wrentv.tv.data.refreshProfiles
import com.wrentv.tv.data.resetMainPin
import com.wrentv.tv.data.saveProfile
import com.wrentv.tv.data.unlockMainProfile
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.android.awaitFrame
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.max
import kotlin.math.roundToInt
import kotlin.math.sin

// Everything about profiles, over the whole app: who's watching, the PIN,
// adding and changing them, and setting up the first. The same on the TV and
// the phone, but for what a remote needs.

private val tv get() = Client.isTv

private sealed interface Step {
    data object Who : Step
    data object Manage : Step
    data object Edit : Step
    data object Pick : Step
    data object Name : Step
    data object Others : Step
    data object News : Step
    data class Pin(val p: Profile, val use: PinUse) : Step
    /** Choosing one, for the profile being changed or for the main profile. */
    data class NewPin(val main: Boolean) : Step
}

private enum class PinUse { Open, Manage, Add }

private sealed interface Question {
    data object Delete : Question
    data object Rating : Question
    data class Forgot(val p: Profile) : Question
}

/** A profile as it's being changed. */
private data class Draft(
    val id: String? = null,
    val name: String = "",
    val avatar: String = Monsters.EGG,
    val color: String? = null,
    val main: Boolean = false,
    val kids: Boolean = false,
    val rating: String = "TV-PG",
    val hadPin: Boolean = false,
    /** A new PIN, or "" to take it away. */
    val pin: String? = null,
) {
    constructor(p: Profile) : this(p.id, p.name, p.avatar, p.color?.ifEmpty { null }, p.main, p.kids, p.kidsRating ?: "TV-PG", p.hasPin)

    val isNew get() = id == null
    val trimmed get() = name.trim()
    val named get() = trimmed.isNotEmpty()
    val hasPin get() = pin?.isNotEmpty() ?: hadPin
    fun withoutPin() = copy(pin = if (hadPin) "" else null)

    /** [others] when the kids settings may be sent: only the main profile's to change. */
    fun change(others: Boolean) = ProfileChange(trimmed, avatar, color ?: "", if (others) kids else null, if (others && kids) rating else null, pin)
}

/** The pages about profiles over whatever the app is showing. [say] shows a short message. */
@Composable
fun ProfileLayer(state: AppState, say: (String) -> Unit) {
    val store = state.profiles
    val page = store.page
    if (page != null && store.waiting == null && tv) {
        // In a window of its own, so the remote can't wander to the page underneath.
        Dialog({ store.page = null }, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) { key(page) { ProfilePages(state, page, say) } }
    } else {
        AnimatedVisibility(page != null, enter = fadeIn(tween(220)), exit = fadeOut(tween(220))) {
            val shown = holdLast(page) ?: return@AnimatedVisibility
            key(shown) { ProfilePages(state, shown, say) }
        }
    }
    val hi = store.greeting
    AnimatedVisibility(hi != null, enter = fadeIn(tween(200)), exit = fadeOut(tween(300))) {
        val p = holdLast(hi) ?: return@AnimatedVisibility
        Box(Modifier.fillMaxSize().background(Wren.background).blockTouches().glow(faceColor(p.avatar, p.color)), contentAlignment = Alignment.Center) {
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(22.dp)) {
                ProfileFace(p, if (tv) 160.dp else 190.dp)
                Words("Hi, ${p.name}", 34.sp, heading = true)
            }
        }
    }
}

/** What was there last, so it can still be drawn while it fades away. */
@Composable
fun <T : Any> holdLast(now: T?): T? {
    val last = remember { mutableStateOf(now) }
    if (now != null) last.value = now
    return now ?: last.value
}

/** Nothing under this is touched. */
@Composable
private fun Modifier.blockTouches(): Modifier = if (tv) this else focusProperties { canFocus = false }.clickable(remember { MutableInteractionSource() }, null) {}

@Composable
private fun ProfilePages(state: AppState, start: ProfilePage, say: (String) -> Unit) {
    val store = state.profiles
    val list = store.list
    val scope = rememberCoroutineScope()
    // The app is still asking who's watching, so there's nothing behind this.
    val atDoor = store.waiting != null
    fun close() { store.page = null }

    // Setting up a new account: a few steps rather than one page.
    var setup by remember { mutableStateOf(start == ProfilePage.Setup) }
    var draft by remember {
        mutableStateOf(when (start) {
            ProfilePage.Setup -> store.main?.let(::Draft)
            is ProfilePage.Edit -> list.firstOrNull { it.id == start.id }?.let(::Draft)
            else -> null
        } ?: Draft())
    }
    var steps by remember {
        mutableStateOf(listOfNotNull(when (start) {
            ProfilePage.Who -> Step.Who
            ProfilePage.Manage -> Step.Manage
            ProfilePage.Add -> Step.Edit
            ProfilePage.News -> Step.News
            ProfilePage.Setup -> if (store.main != null) Step.Name else null
            is ProfilePage.Edit -> if (list.any { it.id == start.id }) Step.Edit else null
            is ProfilePage.Open -> list.firstOrNull { it.id == start.id }?.let { Step.Pin(it, PinUse.Open) }
        }))
    }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var question by remember { mutableStateOf<Question?>(null) }
    // The face the remote was on, for coming back to it.
    var lastFace by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(steps.isEmpty()) { if (steps.isEmpty()) close() }
    val step = steps.lastOrNull() ?: return

    fun go(s: Step) { error = null; steps = steps + s }
    fun back() {
        error = null
        if (steps.size > 1) steps = steps.dropLast(1) else if (atDoor) steps = listOf(Step.Who) else close()
    }
    /** Back to the page of this kind, or where a saved profile leads. */
    fun saved() {
        error = null
        val i = steps.indexOfLast { it == Step.Manage || it == Step.Others }
        if (i >= 0) steps = steps.take(i + 1) else if (atDoor) steps = listOf(Step.Who) else close()
    }
    fun run(f: suspend () -> Unit) {
        if (busy) return
        busy = true
        error = null
        // Opening a profile takes this page away, and must still finish.
        state.scope.launch {
            try { f() } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message ?: "Something went wrong" } finally { busy = false }
        }
    }
    fun open(p: Profile) {
        store.note = null
        lastFace = p.id
        if (p.hasPin) return go(Step.Pin(p, PinUse.Open))
        run {
            try { state.openProfile(p) } catch (e: WrenTVException) {
                if (!e.pinRequired) throw e
                state.refreshProfiles()
                go(Step.Pin(store.list.firstOrNull { it.id == p.id } ?: p, PinUse.Open))
            }
        }
    }
    fun arrived(use: PinUse) {
        steps = steps.filter { it !is Step.Pin }
        if (use == PinUse.Add) { draft = Draft(); go(Step.Edit) } else go(Step.Manage)
    }
    /** Only the main profile changes the others, so it's opened first. */
    fun asMain(use: PinUse) {
        if (!atDoor) return arrived(use)
        val main = store.main ?: return
        if (main.hasPin) return go(Step.Pin(main, use))
        run {
            if (!store.canManage) state.unlockMainProfile(null)
            arrived(use)
        }
    }
    fun startSetup() {
        val main = store.main ?: return close()
        setup = true
        draft = Draft(main)
        steps = listOf(Step.Name)
    }
    fun edit(p: Profile?) { lastFace = p?.id; draft = p?.let(::Draft) ?: Draft(); go(Step.Edit) }
    fun save() = run {
        val new = draft.isNew
        state.saveProfile(draft.id, draft.change(store.canManage && !draft.main))
        if (!atDoor) say(if (new) "${draft.trimmed} is ready" else "Saved")
        saved()
    }

    val canGoBack = step != Step.Who && step != Step.Name && step != Step.Others
    BackHandler(enabled = canGoBack || !atDoor) { if (canGoBack) back() }

    if (step == Step.News) {
        Card("Everyone gets a profile", ::close) {
            Row(Modifier.padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy((-18).dp), verticalAlignment = Alignment.CenterVertically) {
                ProfileFace("oogle", null, "", 86.dp, blinks = true)
                Box(Modifier.offset(y = (-8).dp).background(Wren.surfaceHigh, CircleShape).padding(5.dp)) { ProfileFace("chomp", null, "", 98.dp, blinks = true) }
                ProfileFace("derp", null, "", 86.dp, blinks = true)
            }
            CardNote("Give each person their own history, watchlist and Simkl. Yours stays exactly as it is.")
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Capsule("Not now", ::close)
                Capsule("Set up profiles", ::startSetup, Modifier.focusFirst(), primary = true)
            }
        }
        return
    }

    val tint = when (step) {
        is Step.Pin -> faceColor(step.p.avatar, step.p.color)
        Step.Edit, Step.Pick, Step.Name, is Step.NewPin -> faceColor(draft.avatar, draft.color)
        else -> (state.profile ?: list.firstOrNull())?.let { faceColor(it.avatar, it.color) } ?: Wren.ember
    }
    val glow by animateColorAsState(tint, tween(400), label = "glow")
    Box(Modifier.fillMaxSize().background(Wren.background).blockTouches().glow(glow)) {
        AnimatedContent(step, transitionSpec = { fadeIn(tween(230)) togetherWith fadeOut(tween(130)) }, label = "step") { s ->
            when (s) {
                Step.Who -> Screen { size ->
                    Lockup(if (size.compact) 28.dp else if (tv) 26.dp else 28.dp, Modifier.padding(bottom = if (tv) 22.dp else if (size.compact) 24.dp else 40.dp))
                    BigTitle("Who’s watching?", size)
                    store.note?.let {
                        Row(Modifier.padding(top = 18.dp).background(Color.White.copy(alpha = 0.07f), RoundedCornerShape(14.dp)).padding(horizontal = 16.dp, vertical = 11.dp),
                            horizontalArrangement = Arrangement.spacedBy(9.dp), verticalAlignment = Alignment.CenterVertically) {
                            Symbol(Icons.Outlined.Info, 18.dp)
                            Words(it, small)
                        }
                    }
                    Faces(list, size, badge = { if (it.hasPin) Icons.Rounded.Lock else null }, detail = { if (it.kids) "Kids" else null }, first = lastFace ?: state.profile?.id, enabled = !busy,
                        add = { asMain(PinUse.Add) }, open = ::open)
                    Capsule("Manage profiles", { asMain(PinUse.Manage) }, Modifier.padding(top = if (tv) 20.dp else if (size.compact) 28.dp else 44.dp), icon = Icons.Rounded.Edit, enabled = !busy)
                    Problem(error)
                    LinkWords("Sign out", { state.signOut() }, Modifier.padding(top = 4.dp), Wren.secondary)
                }
                Step.Manage -> Screen(back = if (atDoor) null else ::back, action = "Done" to ::back) { size ->
                    BigTitle("Manage profiles", size, "Pick one to change it.")
                    Faces(list, size, badge = { Icons.Rounded.Edit }, detail = { if (it.main) "Main profile" else if (it.kids) "Kids" else null }, first = lastFace, add = { edit(null) }, open = { edit(it) })
                    if (tv) Capsule("Done", ::back, Modifier.padding(top = 24.dp), primary = true, icon = Icons.Rounded.Check)
                }
                Step.Edit -> EditPage(state, draft, { draft = it }, busy, error, ::back, ::save, { go(Step.Pick) }, { go(Step.NewPin(it)) }, { question = it })
                Step.Pick -> MonsterPicker(state, draft, { draft = it }, setup && draft.main, busy, error, ::back) {
                    if (setup && draft.main) run {
                        state.saveProfile(draft.id, draft.change(false))
                        go(Step.Others)
                    } else back()
                }
                Step.Name -> Screen(step = 1) { size ->
                    ProfileFace(draft.avatar, draft.color, draft.name, if (tv) 120.dp else if (size.compact) 148.dp else 170.dp, Modifier.padding(bottom = 4.dp), blinks = true)
                    Spacer(Modifier.height(18.dp))
                    BigTitle("What should we call you?", size, "This is your profile. You can change it any time.")
                    WrenField(draft.name, { draft = draft.copy(name = it.take(24)) }, "Your name", Modifier.padding(top = 26.dp).widthIn(max = 400.dp).fillMaxWidth().focusFirst()) { if (draft.named) go(Step.Pick) }
                    Capsule("Continue", { go(Step.Pick) }, Modifier.padding(top = 12.dp).widthIn(max = 400.dp).fillMaxWidth(), primary = true, enabled = draft.named, wide = true)
                }
                Step.Others -> Screen(step = 3) { size ->
                    BigTitle("Does anyone else watch here?", size, "Give them a profile, so their shows and history stay out of yours.")
                    Faces(list, size, detail = { if (it.kids) "Kids" else null }, addTitle = "Add someone", focus = false, add = { edit(null) }, open = { edit(it) })
                    Capsule(if (list.size > 1) "Start watching" else "Just me for now", { run { state.enterWaitingProfile() } },
                        Modifier.padding(top = if (tv) 26.dp else 40.dp).widthIn(max = 400.dp).fillMaxWidth().focusFirst(), primary = true, enabled = !busy, wide = true)
                    Problem(error)
                }
                is Step.Pin -> PinPad(Draft(s.p), "Hi, ${s.p.name}", "Type your PIN", null, ::back, { question = Question.Forgot(s.p) }) { pin ->
                    if (s.use == PinUse.Open) state.openProfile(s.p, pin) else {
                        state.unlockMainProfile(pin)
                        arrived(s.use)
                    }
                }
                is Step.NewPin -> {
                    val whose = if (s.main) store.main?.let(::Draft) ?: draft else draft
                    NewPin(whose, ::back) { pin ->
                        val id = store.main?.id
                        if (s.main && id != null) state.saveProfile(id, ProfileChange(pin = pin)) else draft = draft.copy(pin = pin)
                        back()
                    }
                }
                Step.News -> {}
            }
        }
    }

    when (val q = question) {
        null -> {}
        Question.Delete -> Card("Delete ${draft.trimmed}?", { question = null }) {
            ProfileFace(draft.avatar, draft.color, draft.name, 86.dp)
            CardNote("${draft.trimmed}’s history, watchlist, settings and Simkl link are deleted. This can’t be undone.")
            Problem(error)
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Capsule("Cancel", { question = null }, Modifier.focusFirst(), enabled = !busy)
                Capsule("Delete", {
                    val id = draft.id
                    if (id != null) run {
                        state.deleteProfile(id)
                        question = null
                        if (!atDoor) say("${draft.trimmed} was deleted")
                        saved()
                    }
                }, danger = true, enabled = !busy)
            }
        }
        Question.Rating -> Card("Highest rating", { question = null }) {
            Column(Modifier.fillMaxWidth()) {
                ratings(draft.rating).forEach { (value, name) ->
                    val on = value == draft.rating
                    Press({ draft = draft.copy(rating = value); question = null }, Modifier.fillMaxWidth().then(if (on) Modifier.focusFirst() else Modifier), RoundedCornerShape(12.dp), ring = false) { focused ->
                        Row(Modifier.fillMaxWidth().background(if (focused) Color.White.copy(alpha = 0.14f) else Color.Transparent, RoundedCornerShape(12.dp)).padding(horizontal = 14.dp, vertical = 12.dp),
                            verticalAlignment = Alignment.CenterVertically) {
                            Words(name, body, Modifier.weight(1f), weight = if (on) FontWeight.SemiBold else FontWeight.Medium)
                            if (on) Tick()
                        }
                    }
                }
            }
        }
        is Question.Forgot -> if (q.p.main) ForgotMainPin(state) { question = null } else Card("Forgot the PIN?", { question = null }) {
            val main = store.main?.name ?: "The main profile"
            CardNote("$main can remove it: open $main’s profile, then Manage profiles, then ${q.p.name}.")
            Capsule("OK", { question = null }, Modifier.focusFirst(), primary = true)
        }
    }
}

private fun ratings(now: String) = if (KidsRatings.any { it.first == now }) KidsRatings else KidsRatings + (now to now)

// Changing one

@Composable
private fun EditPage(
    state: AppState, draft: Draft, set: (Draft) -> Unit, busy: Boolean, error: String?,
    back: () -> Unit, save: () -> Unit, pick: () -> Unit, newPin: (main: Boolean) -> Unit, ask: (Question) -> Unit,
) {
    val main = state.profiles.main
    val manages = state.profiles.canManage
    val finish = if (draft.isNew) if (tv) "Create profile" else "Create" else "Save"
    val face = @Composable { size: Dp ->
        Box {
            Press(pick, if (tv && !draft.isNew) Modifier.focusFirst() else Modifier, label = "Change monster") { ProfileFace(draft.avatar, draft.color, draft.name, size, blinks = true) }
            FaceBadge(Icons.Rounded.Edit, 34.dp, Modifier.align(Alignment.BottomEnd))
        }
    }
    val change = if (draft.avatar == Monsters.EGG) "Pick a monster" else "Change monster"
    val boxes = @Composable {
        RowBox {
            Row(Modifier.padding(start = 14.dp, end = if (tv) 8.dp else 14.dp).heightIn(min = 58.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Words("Name", body, weight = FontWeight.SemiBold)
                if (tv) Spacer(Modifier.weight(1f))
                WrenField(draft.name, { set(draft.copy(name = it.take(24))) }, "Their name", if (tv) Modifier.width(250.dp).then(if (draft.isNew) Modifier.focusFirst() else Modifier) else Modifier.weight(1f).padding(vertical = 6.dp), big = false,
                    align = if (tv) TextAlign.Center else TextAlign.End)
            }
            if (manages && !draft.main) {
                Line()
                OnOff("Kids’ profile", "Hides titles above a rating, unrated titles, Live TV and Settings", draft.kids) { set(draft.copy(kids = !draft.kids)) }
                AnimatedVisibility(draft.kids) {
                    Column {
                        Line()
                        PressRow("Highest rating", null, { ask(Question.Rating) }) {
                            Words(ratings(draft.rating).first { it.first == draft.rating }.second, body, color = it.copy(alpha = 0.8f))
                            Symbol(Icons.AutoMirrored.Rounded.KeyboardArrowRight, 22.dp, it.copy(alpha = 0.6f))
                        }
                        // A child could open the main profile.
                        if (main != null && !main.hasPin) {
                            Line()
                            Row(Modifier.padding(horizontal = 14.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                                Symbol(Icons.Rounded.WarningAmber, 20.dp, Wren.warn)
                                Words("${main.name}’s profile has no PIN, so ${if (draft.named) draft.trimmed else "they"} could open it.", small, Modifier.weight(1f), color = Wren.warn)
                                LinkWords("Add PIN", { newPin(true) }, color = Wren.cream)
                            }
                        }
                    }
                }
            }
        }
        RowBox {
            OnOff("PIN", if (draft.hasPin) "Asked for each time this profile opens" else "Anyone on this account can open this profile", draft.hasPin) {
                if (draft.hasPin) set(draft.withoutPin()) else newPin(false)
            }
            if (draft.hasPin) {
                Line()
                PressRow("Change PIN", null, { newPin(false) }) { Symbol(Icons.AutoMirrored.Rounded.KeyboardArrowRight, 22.dp, it.copy(alpha = 0.6f)) }
            }
        }
        if (draft.main) EditNote("This is the main profile. It adds and removes the others, and it’s the only one that can manage the server.")
        else if (draft.isNew) EditNote("Starts with an empty history, watchlist and settings.")
        else if (manages) RowBox { PressRow("Delete profile", null, { ask(Question.Delete) }, color = Wren.bad, icon = Icons.Rounded.DeleteOutline) {} }
    }
    if (tv) {
        Row(Modifier.fillMaxSize().padding(horizontal = 80.dp), horizontalArrangement = Arrangement.spacedBy(44.dp)) {
            Column(Modifier.width(230.dp).align(Alignment.CenterVertically), horizontalAlignment = Alignment.CenterHorizontally) {
                Words(if (draft.isNew) "New profile" else "Edit profile", 27.sp, Modifier.padding(bottom = 18.dp), heading = true)
                face(150.dp)
                Words(change, 15.sp, Modifier.padding(top = 8.dp, bottom = 16.dp), color = Wren.emberText, weight = FontWeight.Medium)
                Capsule(finish, save, primary = true, icon = Icons.Rounded.Check, enabled = !busy && draft.named)
                Problem(error)
            }
            Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).heightIn(min = 540.dp).padding(vertical = 36.dp), verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically)) { boxes() }
        }
        return
    }
    Screen(back = back, title = if (draft.isNew) "New profile" else "Edit profile", action = finish to save, waiting = busy || !draft.named) {
        Column(Modifier.widthIn(max = 620.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
            face(128.dp)
            LinkWords(change, pick)
            Problem(error)
            boxes()
        }
    }
}

@Composable
private fun RowBox(content: @Composable ColumnScope.() -> Unit) {
    val shape = RoundedCornerShape(16.dp)
    Column(Modifier.fillMaxWidth().background(Wren.surface, shape).border(1.dp, Color.White.copy(alpha = 0.06f), shape).padding(4.dp), content = content)
}

@Composable
private fun Line() = Box(Modifier.fillMaxWidth().padding(horizontal = 12.dp).height(1.dp).background(Color.White.copy(alpha = 0.07f)))

/** A whole row that's pressed; [end] is drawn in the color it's handed. */
@Composable
private fun PressRow(title: String, detail: String?, onClick: () -> Unit, color: Color = Wren.cream, icon: ImageVector? = null, end: @Composable (Color) -> Unit) {
    Press(onClick, Modifier.fillMaxWidth(), RoundedCornerShape(13.dp), ring = false, grow = 1.01f) { focused ->
        val ink = if (focused) Wren.ink else color
        Row(Modifier.fillMaxWidth().background(if (focused) Wren.cream else Color.Transparent, RoundedCornerShape(13.dp)).heightIn(min = 54.dp).padding(horizontal = 12.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            if (icon != null) Symbol(icon, 21.dp, ink)
            Column(Modifier.weight(1f)) {
                Words(title, body, weight = FontWeight.SemiBold, color = ink)
                if (detail != null) Words(detail, small, color = if (focused) Wren.ink.copy(alpha = 0.7f) else Wren.secondary)
            }
            end(ink)
        }
    }
}

@Composable
private fun OnOff(title: String, detail: String, on: Boolean, flip: () -> Unit) = PressRow(title, detail, flip) { ink ->
    Box(Modifier.semantics { contentDescription = if (on) "On" else "Off" }.then(if (ink == Wren.ink && !on) Modifier.background(Wren.ink.copy(alpha = 0.35f), CircleShape) else Modifier)) { EmberSwitch(on) }
}

@Composable
private fun EditNote(text: String) = Words(text, small, Modifier.fillMaxWidth().padding(horizontal = 6.dp), color = Wren.secondary)

// The PIN

/** Four numbers, by touch, remote or keyboard. [done] does what the PIN is for, or throws what's wrong with it. */
@Composable
private fun PinPad(face: Draft, title: String, hint: String, problem: String?, back: () -> Unit, forgot: (() -> Unit)?, done: suspend (String) -> Unit) {
    val still = stillMotion()
    val scope = rememberCoroutineScope()
    var typed by remember { mutableStateOf("") }
    var wrong by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    var wait by remember { mutableIntStateOf(0) }
    val shake = remember { Animatable(0f) }
    LaunchedEffect(wait > 0) { while (wait > 0) { delay(1_000); wait-- } }

    fun fail(why: String) {
        wrong = why
        typed = ""
        if (!still) scope.launch { shake.snapTo(0f); shake.animateTo(1f, tween(400)) }
    }
    fun press(n: String) {
        if (typed.length >= 4 || busy || wait > 0) return
        wrong = null
        typed += n
        if (typed.length < 4) return
        busy = true
        scope.launch {
            try {
                done(typed)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                val pin = (e as? WrenTVException)?.takeIf { it.pinRequired }
                if (pin != null) wait = pin.retryAfter ?: 0
                fail(if (pin != null) "That’s not it. Try again." else e.message ?: "Something went wrong")
            } finally {
                busy = false
            }
        }
    }
    fun erase() { typed = typed.dropLast(1) }

    Screen(back = back, keys = { k ->
        val n = when (k) {
            Key.Zero, Key.NumPad0 -> "0"; Key.One, Key.NumPad1 -> "1"; Key.Two, Key.NumPad2 -> "2"; Key.Three, Key.NumPad3 -> "3"; Key.Four, Key.NumPad4 -> "4"
            Key.Five, Key.NumPad5 -> "5"; Key.Six, Key.NumPad6 -> "6"; Key.Seven, Key.NumPad7 -> "7"; Key.Eight, Key.NumPad8 -> "8"; Key.Nine, Key.NumPad9 -> "9"
            else -> null
        }
        if (n != null) press(n) else if (k == Key.Backspace) erase()
        n != null || k == Key.Backspace
    }) { size ->
        val key = if (tv) 56.dp else if (size.compact && size.height > 700.dp) 76.dp else 64.dp
        ProfileFace(face.avatar, face.color, face.name, if (tv) 92.dp else if (size.height > 700.dp) 104.dp else 84.dp, blinks = true)
        Spacer(Modifier.height(if (tv) 12.dp else 18.dp))
        BigTitle(title, size)
        Row(Modifier.padding(top = if (tv) 18.dp else 24.dp, bottom = 10.dp).offset { IntOffset((sin(shake.value * PI * 4) * 11.dp.toPx()).roundToInt(), 0) }
            .semantics { contentDescription = "${typed.length} of 4 numbers typed" }, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
            repeat(4) { i ->
                Box(Modifier.size(16.dp).then(if (i < typed.length) Modifier.background(Wren.cream, CircleShape) else Modifier.border(2.dp, Wren.cream.copy(alpha = 0.45f), CircleShape)))
            }
        }
        val before = problem.takeIf { typed.isEmpty() }
        Words(if (wait > 0) "Too many tries. Wait $wait second${if (wait == 1) "" else "s"}." else wrong ?: before ?: hint, small, Modifier.heightIn(min = 24.dp),
            color = if (wait > 0 || wrong != null || before != null) Wren.bad else Wren.secondary, align = TextAlign.Center)
        val number = @Composable { n: Int -> KeyCap("$n", key, if (n == 1) Modifier.focusFirst() else Modifier, enabled = wait == 0) { press("$n") } }
        if (tv) {
            // Two short rows, so it all fits and nothing is far away.
            Column(Modifier.padding(top = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) { (1..6).forEach { number(it) } }
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    (7..9).forEach { number(it) }
                    number(0)
                    KeyCap("Delete", key, Modifier, width = key * 2 + 12.dp, enabled = wait == 0) { erase() }
                }
            }
        } else {
            Column(Modifier.padding(top = 14.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                for (r in 0..2) Row(horizontalArrangement = Arrangement.spacedBy(22.dp)) { (1..3).forEach { number(r * 3 + it) } }
                Row(horizontalArrangement = Arrangement.spacedBy(22.dp)) {
                    KeyCap("Cancel", key, plain = true, onClick = back)
                    number(0)
                    KeyCap("Delete", key, plain = true, enabled = wait == 0) { erase() }
                }
            }
        }
        if (forgot != null) LinkWords("Forgot PIN?", forgot, Modifier.padding(top = if (tv) 8.dp else 10.dp))
    }
}

@Composable
private fun KeyCap(text: String, size: Dp, modifier: Modifier = Modifier, plain: Boolean = false, width: Dp = size, enabled: Boolean = true, onClick: () -> Unit) {
    Press(onClick, modifier, CircleShape, ring = false, grow = 1.08f) { focused ->
        Box(Modifier.size(width, size).background(if (focused) Wren.cream else if (plain) Color.Transparent else Wren.cream.copy(alpha = 0.1f), CircleShape).alpha(if (enabled) 1f else 0.5f), contentAlignment = Alignment.Center) {
            if (text.length == 1) Words(text, (size.value * 0.38f).sp, heading = true, color = if (focused) Wren.ink else Wren.cream)
            else Words(text, 15.sp, weight = FontWeight.SemiBold, color = if (focused) Wren.ink else Wren.cream, lines = 1)
        }
    }
}

/** Asked for twice, so a slip doesn't lock anyone out. */
@Composable
private fun NewPin(face: Draft, back: () -> Unit, done: suspend (String) -> Unit) {
    var first by remember { mutableStateOf<String?>(null) }
    var mismatch by remember { mutableStateOf(false) }
    val again = first
    BackHandler(enabled = again != null) { first = null }
    // A pad of its own each time, with nothing typed.
    key(again) {
        PinPad(face, if (again == null) "Choose a PIN" else "Type it again", if (again == null) "4 numbers. You’ll need it to open this profile." else "So we know it’s right",
            if (mismatch) "Those didn’t match. Start again." else null, { if (again == null) back() else first = null }, null) { pin ->
            if (again == null) { mismatch = false; first = pin }
            else if (pin != again) { mismatch = true; first = null }
            else done(pin)
        }
    }
}

/** The main profile's PIN is anyone's to remove who can sign in again. */
@Composable
private fun ForgotMainPin(state: AppState, close: () -> Unit) {
    var password by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    fun go() {
        if (password.isEmpty() || busy) return
        busy = true
        error = null
        state.scope.launch {
            try { state.resetMainPin(password); close() } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message ?: "Something went wrong" } finally { busy = false }
        }
    }
    Card("Forgot the PIN?", close) {
        CardNote("Type the ${if (state.account != null) "Wren TV account’s" else "account’s"} password to remove it.")
        WrenField(password, { password = it }, "Password", Modifier.fillMaxWidth().focusFirst(), secret = true, onDone = ::go)
        Problem(error)
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Capsule("Cancel", close)
            Capsule("Remove PIN", ::go, primary = true, enabled = password.isNotEmpty() && !busy)
        }
    }
}

// Picking a monster

private val Hues = listOf("#E04A2A" to "orange", "#FFC145" to "yellow", "#35A862" to "green", "#12AFA2" to "teal", "#3B79F7" to "blue", "#6B4BD8" to "purple", "#DB2F8D" to "pink", "#33204F" to "plum")

private enum class Hatch { None, Shaking, Open }

@Composable
private fun MonsterPicker(state: AppState, draft: Draft, set: (Draft) -> Unit, setup: Boolean, busy: Boolean, error: String?, back: () -> Unit, done: () -> Unit) {
    val still = stillMotion()
    val scope = rememberCoroutineScope()
    var hatch by remember { mutableStateOf(Hatch.None) }
    val tilt = remember { Animatable(0f) }
    val bounce = remember { Animatable(1f) }
    val fly = remember { Animatable(0f) }

    suspend fun pop(from: Float) { bounce.snapTo(from); bounce.animateTo(1f, spring(0.5f, Spring.StiffnessMediumLow)) }
    /** The first one hatches out of the egg. */
    fun choose(id: String) {
        if (hatch == Hatch.Shaking) return
        // A remote's second OK takes it, saving the trip to the button.
        if (id == draft.avatar) { if (tv && !busy) done(); return }
        val egg = draft.avatar == Monsters.EGG
        set(draft.copy(avatar = id, color = null))
        if (still) return
        scope.launch {
            if (!egg) return@launch pop(0.86f)
            hatch = Hatch.Shaking
            for (a in listOf(-9f, 9f, -9f, 9f, 0f)) tilt.animateTo(a, tween(130))
            fly.snapTo(0f)
            hatch = Hatch.Open
            launch { pop(0.55f) }
            fly.animateTo(1f, tween(800, easing = WrenEasing))
            hatch = Hatch.None
        }
    }
    fun surprise() {
        val taken = state.profiles.list.map { it.avatar }.toSet() + Monsters.EGG + draft.avatar
        (Monsters.all.filter { it.id !in taken }.randomOrNull() ?: Monsters.all.randomOrNull())?.let { if (it.id != draft.avatar) choose(it.id) }
    }
    val doneTitle = if (draft.avatar == Monsters.EGG) { if (setup) "Stay an egg" else "Keep the egg" }
        else if (setup) "Continue" else "Use ${Monsters.named(draft.avatar)?.name ?: "it"}"

    val stage = @Composable { size: Dp ->
        val m = Monsters.named(draft.avatar)
        Column(horizontalAlignment = Alignment.CenterHorizontally) {
            Box(contentAlignment = Alignment.Center) {
                val shaking = hatch == Hatch.Shaking
                ProfileFace(if (shaking) Monsters.EGG else draft.avatar, if (shaking) null else draft.color, draft.name, size,
                    Modifier.graphicsLayer { rotationZ = tilt.value; transformOrigin = TransformOrigin(0.5f, 1f) }.graphicsLayer { scaleX = bounce.value; scaleY = bounce.value }, blinks = true)
                if (hatch == Hatch.Open) repeat(12) { i ->
                    val a = i * PI / 6
                    androidx.compose.foundation.Canvas(Modifier.size(20.dp).graphicsLayer {
                        translationX = (cos(a) * size.toPx() * 0.95 * fly.value).toFloat()
                        translationY = (sin(a) * size.toPx() * 0.95 * fly.value).toFloat()
                        rotationZ = i * 70f * fly.value
                        alpha = 1 - fly.value
                    }) {
                        val w = this.size.width
                        drawPath(Path().apply { moveTo(w * 0.1f, 0f); lineTo(w, w * 0.28f); lineTo(w * 0.7f, w); lineTo(0f, w * 0.7f); close() }, Color(0xFFFFF1D8))
                    }
                }
            }
            Words(if (draft.avatar == Monsters.EGG) "An egg" else m?.name ?: "", if (tv) 25.sp else 24.sp, Modifier.padding(top = 8.dp), heading = true)
            Words(m?.line ?: " ", if (tv) 14.sp else body, color = Wren.secondary, lines = 1)
            Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(if (tv) 0.dp else 7.dp)) {
                val own = Hues.firstOrNull { hexColor(it.first) == m?.color }?.first
                (listOf(null) + Hues.map { it.first }.filter { it != own }.take(6)).forEach { v ->
                    val on = draft.color == v
                    Press({ set(draft.copy(color = v)) }, label = if (v == null) "Its own color" else "Color ${Hues.first { it.first == v }.second}", ring = false, grow = 1.15f) { focused ->
                        Box(Modifier.size(if (tv) 32.dp else 38.dp, if (tv) 32.dp else 42.dp), contentAlignment = Alignment.Center) {
                            Box(Modifier.size(if (tv) 32.dp else 38.dp).then(if (on || focused) Modifier.border(2.5.dp, if (focused) Color.White else Wren.cream.copy(alpha = if (tv) 0.6f else 1f), CircleShape) else Modifier))
                            Box(Modifier.size(if (tv) 21.dp else 28.dp).background(v?.let(::hexColor) ?: m?.color ?: Wren.ember, CircleShape).border(1.dp, Color.White.copy(alpha = 0.18f), CircleShape))
                        }
                    }
                }
            }
            Problem(error)
        }
    }
    val grid = @Composable { columns: Int, gap: Dp, pad: PaddingValues, modifier: Modifier ->
        val used = state.profiles.list.filter { it.id != draft.id && it.avatar != Monsters.EGG }.associate { it.avatar to it.name }
        LazyVerticalGrid(GridCells.Fixed(columns), modifier.focusGroup(), contentPadding = pad, horizontalArrangement = Arrangement.spacedBy(gap), verticalArrangement = Arrangement.spacedBy(gap)) {
            items(Monsters.all, key = { it.id }) { x ->
                val on = x.id == draft.avatar
                BoxWithConstraints(contentAlignment = Alignment.Center) {
                    val w = maxWidth
                    Press({ choose(x.id) }, (if (on) Modifier.focusFirst() else Modifier).size(w), label = x.name, ring = false, grow = 1.1f) { focused ->
                        ProfileFace(x.id, null, x.name, w - 10.dp)
                        if (on || focused) Box(Modifier.size(w).border(3.dp, if (focused) Color.White else Wren.ember, CircleShape))
                    }
                    used[x.id]?.let {
                        Words(it.substringBefore(' '), 11.sp, Modifier.align(Alignment.BottomCenter).offset(y = 3.dp).background(Wren.raisedHigh, CircleShape).padding(horizontal = 8.dp, vertical = 1.dp),
                            weight = FontWeight.SemiBold, color = Wren.secondary, lines = 1)
                    }
                }
            }
        }
    }

    BoxWithConstraints(Modifier.fillMaxSize().then(if (tv) Modifier else Modifier.safeDrawingPadding())) {
        val compact = maxWidth < 700.dp && !tv
        val short = maxHeight < 700.dp
        val wide = maxWidth > 960.dp
        Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
            if (compact) {
                Bar(back, if (setup) "" else "Pick a monster", null, false, if (setup) 2 else null)
                stage(148.dp)
                grid(4, 14.dp, PaddingValues(20.dp, 15.dp, 20.dp, 24.dp), Modifier.weight(1f).padding(top = 8.dp))
                Row(Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 12.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Press(::surprise, label = "Surprise me", ring = false) { Box(Modifier.size(48.dp).background(Wren.cream.copy(alpha = 0.11f), CircleShape), contentAlignment = Alignment.Center) { Symbol(Icons.Rounded.Casino, 22.dp) } }
                    Capsule(doneTitle, done, Modifier.weight(1f), primary = true, enabled = !busy, wide = true)
                }
            } else {
                if (tv) Box(Modifier.height(28.dp), contentAlignment = Alignment.BottomCenter) { if (setup) Steps(2) } else Bar(back, "", null, false, if (setup) 2 else null)
                Words(if (setup) "Pick a monster, ${draft.trimmed}" else "Pick a monster", if (tv) 32.sp else 38.sp, Modifier.padding(bottom = if (tv) 6.dp else 22.dp, top = if (tv) 10.dp else 0.dp), heading = true)
                Row(Modifier.widthIn(max = 1080.dp).weight(1f).padding(horizontal = if (tv) 52.dp else 48.dp), horizontalArrangement = Arrangement.spacedBy(if (tv) 30.dp else 46.dp)) {
                    Column(Modifier.width(if (tv) 240.dp else 300.dp).padding(top = 12.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        stage(if (tv) 150.dp else if (short) 180.dp else 236.dp)
                        Capsule(doneTitle, done, Modifier.fillMaxWidth(), primary = true, enabled = !busy, wide = true)
                        Capsule("Surprise me", ::surprise, icon = Icons.Rounded.Casino)
                    }
                    grid(if (tv) 7 else if (wide) 6 else 4, if (tv) 13.dp else 20.dp, PaddingValues(12.dp, 12.dp, 12.dp, 40.dp), Modifier.weight(1f))
                }
            }
        }
    }
}

// Parts

private val body = 16.sp
private val small = 13.5.sp

private class ScreenSize(val width: Dp, val height: Dp) { val compact get() = width < 700.dp && !tv }

@Composable
fun Lockup(height: Dp, modifier: Modifier = Modifier) {
    Image(painterResource(com.wrentv.core.R.drawable.lockup), "Wren TV", modifier.height(height))
}

/** The colored light over the top of these pages. */
private fun Modifier.glow(color: Color): Modifier = drawBehind {
    val at = Offset(size.width / 2, -size.height * 0.05f)
    drawRect(Brush.radialGradient(listOf(color.copy(alpha = 0.3f), color.copy(alpha = 0f)), at, max(size.width * 0.7f, size.height * 0.6f)))
}

/** Where a remote starts on a page. On a phone it does nothing. */
@Composable
private fun Modifier.focusFirst(): Modifier {
    if (!tv) return this
    val fr = remember { FocusRequester() }
    LaunchedEffect(Unit) {
        // The page's own fade begins first, and a list may lay out late.
        repeat(8) {
            awaitFrame()
            if (runCatching { fr.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
            delay(40)
        }
    }
    return focusRequester(fr)
}

@Composable
private fun Steps(n: Int, modifier: Modifier = Modifier) {
    Row(modifier.semantics { contentDescription = "Step $n of 3" }, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
        for (i in 1..3) Box(Modifier.size(24.dp, 4.dp).background(if (i <= n) Wren.ember else Color.White.copy(alpha = 0.19f), CircleShape))
    }
}

/** The way back, the page's name and what finishes it. A TV has none: its remote has Back. */
@Composable
private fun Bar(back: (() -> Unit)?, title: String, action: Pair<String, () -> Unit>?, waiting: Boolean, step: Int?) {
    Box(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp).height(48.dp)) {
        if (back != null) Press(back, Modifier.align(Alignment.CenterStart), label = "Back") {
            Box(Modifier.size(44.dp).background(Wren.cream.copy(alpha = 0.11f), CircleShape), contentAlignment = Alignment.Center) { Symbol(Icons.AutoMirrored.Rounded.ArrowBack, 22.dp) }
        }
        if (step != null) Steps(step, Modifier.align(Alignment.Center)) else Words(title, 17.sp, Modifier.align(Alignment.Center), heading = true)
        if (action != null) LinkWords(action.first, action.second, Modifier.align(Alignment.CenterEnd), enabled = !waiting)
    }
}

/** One of these pages: in the middle, scrolling when it has to. */
@Composable
private fun Screen(
    back: (() -> Unit)? = null, title: String = "", action: Pair<String, () -> Unit>? = null, waiting: Boolean = false, step: Int? = null,
    keys: ((Key) -> Boolean)? = null, content: @Composable ColumnScope.(ScreenSize) -> Unit,
) {
    val typing = if (keys == null) Modifier else Modifier.onKeyEvent { it.type == KeyEventType.KeyDown && keys(it.key) }
    BoxWithConstraints(Modifier.fillMaxSize().then(typing).then(if (tv) Modifier else Modifier.safeDrawingPadding())) {
        val size = ScreenSize(maxWidth, maxHeight)
        Column(Modifier.fillMaxSize()) {
            if (!tv) Bar(back, title, action, waiting, step)
            BoxWithConstraints(Modifier.weight(1f)) {
                val room = maxHeight
                Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).heightIn(min = room).padding(horizontal = 20.dp).padding(top = if (tv) 24.dp else 6.dp, bottom = if (tv) 24.dp else 40.dp),
                    horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = if (title.isEmpty()) Arrangement.Center else Arrangement.Top) { content(size) }
                if (tv && step != null) Steps(step, Modifier.align(Alignment.TopCenter).padding(top = 26.dp))
            }
        }
    }
}

@Composable
private fun BigTitle(text: String, size: ScreenSize, lead: String? = null) {
    Words(text, if (tv) 34.sp else if (size.compact) 30.sp else 38.sp, heading = true, align = TextAlign.Center)
    if (lead != null) Words(lead, body, Modifier.padding(top = 6.dp).widthIn(max = if (tv) 560.dp else 440.dp), color = Wren.secondary, align = TextAlign.Center)
}

@Composable
private fun Problem(text: String?) {
    if (text != null) Words(text, small, Modifier.padding(top = 10.dp), color = Wren.bad, align = TextAlign.Center)
}

/** Everyone's faces, as many across as fit, and one to add someone. */
@Composable
private fun Faces(
    profiles: List<Profile>, m: ScreenSize, badge: (Profile) -> ImageVector? = { null }, detail: (Profile) -> String? = { null }, addTitle: String = "Add profile",
    first: String? = null, focus: Boolean = true, enabled: Boolean = true, add: () -> Unit, open: (Profile) -> Unit,
) {
    val many = profiles.size > 6
    // Up to six people and Add stay on one line of a TV.
    val cells = profiles.size + 1
    val size = if (tv) if (many) 96.dp else ((860.dp - 20.dp * (cells - 1)) / cells - 14.dp).coerceIn(90.dp, 124.dp) else if (m.compact) if (many) 92.dp else 116.dp else if (many) 118.dp else 146.dp
    val gap = if (tv) if (cells > 5) 20.dp else 26.dp else if (m.compact) if (many) 18.dp else 26.dp else if (many) 30.dp else 40.dp
    val start = profiles.firstOrNull { it.id == first } ?: profiles.firstOrNull()
    FlowRow(Modifier.padding(top = if (tv) 26.dp else if (m.compact) 28.dp else 46.dp).widthIn(max = if (tv) 860.dp else if (m.compact) 340.dp else if (many) 880.dp else 960.dp),
        horizontalArrangement = Arrangement.spacedBy(gap, Alignment.CenterHorizontally), verticalArrangement = Arrangement.spacedBy(if (tv) 14.dp else if (many) 20.dp else 26.dp)) {
        profiles.forEach { p ->
            key(p.id) {
                FaceCell(p.name, detail(p), size, if (focus && p.id == start?.id) Modifier.focusFirst() else Modifier, { if (enabled) open(p) }) {
                    ProfileFace(p, size, blinks = true)
                    badge(p)?.let { FaceBadge(it, max(26f, size.value * 0.25f).dp, Modifier.align(Alignment.BottomEnd)) }
                }
            }
        }
        FaceCell(addTitle, null, size, Modifier, { if (enabled) add() }) { AddFace(size) }
    }
}

@Composable
private fun FaceCell(name: String, detail: String?, size: Dp, modifier: Modifier, onClick: () -> Unit, face: @Composable androidx.compose.foundation.layout.BoxScope.() -> Unit) {
    Press(onClick, modifier, RoundedCornerShape(size / 2, size / 2, 16.dp, 16.dp), ring = false, grow = 1.08f) { focused ->
        Column(Modifier.width(size + if (tv) 14.dp else 0.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            // The ring goes round the face alone, not the name, and behind the badge on its corner.
            Box(Modifier.size(size + if (tv) 14.dp else 0.dp), contentAlignment = Alignment.Center) {
                if (focused) Box(Modifier.matchParentSize().border(3.dp, Wren.cream, CircleShape))
                Box(Modifier.size(size), content = face)
            }
            Words(name, body, Modifier.padding(top = if (tv) 6.dp else 11.dp), weight = FontWeight.SemiBold, color = if (focused || !tv) Wren.cream else Wren.cream.copy(alpha = 0.75f), lines = 1, align = TextAlign.Center)
            if (detail != null) Words(detail, small, color = Wren.secondary, lines = 1, align = TextAlign.Center)
        }
    }
}

@Composable
private fun CardNote(text: String) = Words(text, body, color = Wren.secondary, align = TextAlign.Center)

/** A question over one of these pages. */
@Composable
private fun Card(title: String, close: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    Dialog(close, DialogProperties(usePlatformDefaultWidth = false)) {
        val shape = RoundedCornerShape(24.dp)
        Column(Modifier.padding(20.dp).widthIn(max = if (tv) 460.dp else 420.dp).background(Wren.surfaceHigh, shape).border(1.dp, Color.White.copy(alpha = 0.09f), shape).padding(24.dp),
            horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(18.dp)) {
            Words(title, 22.sp, heading = true, align = TextAlign.Center)
            content()
        }
    }
}
