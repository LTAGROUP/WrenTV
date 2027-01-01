namespace WrenTV.Core;

// Profiles: several people on one account, each with their own history,
// watchlist and settings. The server keeps them and says who a token is for,
// so switching means swapping the app's token for another person's.
//
// Only the open profile's token is ever saved. The one from signing in is the
// main profile's, and keeping it beside a child's would be a way around its PIN.

public sealed class Profile
{
    public string Id { get; set; } = "";
    public string Name { get; set; } = "";
    /// One of Monster.All, unless a newer app picked it.
    public string Avatar { get; set; } = "";
    /// "#rrggbb", or null for the monster's own.
    public string? Color { get; set; }
    /// The account's first profile, which looks after the others.
    public bool Main { get; set; }
    public bool Kids { get; set; }
    public string? KidsRating { get; set; }
    public bool HasPin { get; set; }

    /// A line about it for settings.
    public string About(bool now)
    {
        var parts = new List<string>();
        if (Main) parts.Add("Main profile");
        if (Kids) parts.Add("Kids" + (KidsRating is { } r ? $", up to {ProfileDraft.Ratings(r).First(x => x.Id == r).Name}" : ""));
        if (HasPin) parts.Add("PIN");
        if (now) parts.Add("Watching now");
        return parts.Count == 0 ? "No PIN" : string.Join(" · ", parts);
    }
}

public sealed class ProfileList
{
    public List<Profile> Profiles { get; set; } = [];
    /// The open profile may add, change and delete the others.
    public bool CanManage { get; set; }
    /// A new account that hasn't picked a name and monster yet.
    public bool Setup { get; set; }
}

/// What to change about a profile. Whatever is null stays as it is.
public sealed class ProfileChange
{
    public string? Name { get; set; }
    public string? Avatar { get; set; }
    /// "" for the monster's own.
    public string? Color { get; set; }
    public bool? Kids { get; set; }
    public string? KidsRating { get; set; }
    /// Four numbers, or "" to remove it.
    public string? Pin { get; set; }
}

public sealed class OpenedProfile
{
    public string Token { get; set; } = "";
    public Profile Profile { get; set; } = new();
}

/// A profile as it's being changed.
public sealed class ProfileDraft
{
    public string? Id { get; }
    public string Name { get; set; } = "";
    public string Avatar { get; set; } = Monster.Egg;
    public string? Color { get; set; }
    public bool Main { get; }
    public bool Kids { get; set; }
    public string Rating { get; set; } = "TV-PG";
    readonly bool hadPin;
    /// A new PIN, or "" to take it away.
    public string? Pin { get; set; }

    public ProfileDraft() { }
    public ProfileDraft(Profile p)
    {
        Id = p.Id;
        Name = p.Name;
        Avatar = p.Avatar;
        Color = string.IsNullOrEmpty(p.Color) ? null : p.Color;
        Main = p.Main;
        Kids = p.Kids;
        Rating = p.KidsRating ?? Rating;
        hadPin = p.HasPin;
    }

    public bool IsNew => Id == null;
    public string Trimmed => Name.Trim();
    public bool Named => Trimmed.Length > 0;
    public bool HasPin => Pin is { } p ? p.Length > 0 : hadPin;
    public void RemovePin() => Pin = hadPin ? "" : null;

    /// others when the kids settings may be sent: only the main profile's to change.
    public ProfileChange Change(bool others) => new()
    {
        Name = Trimmed, Avatar = Avatar, Color = Color ?? "", Kids = others ? Kids : null, KidsRating = others && Kids ? Rating : null, Pin = Pin,
    };

    /// The server goes by age, so films and shows share each of these.
    public static List<(string Id, string Name)> Ratings(string now)
    {
        List<(string, string)> usual = [("TV-G", "G and TV-G"), ("TV-Y7", "TV-Y7"), ("TV-PG", "PG and TV-PG"), ("PG-13", "PG-13"), ("TV-14", "TV-14")];
        if (usual.All(u => u.Item1 != now)) usual.Add((now, now));
        return usual;
    }
}

public static class ProfileCalls
{
    public static Task<ProfileList> Profiles(this WrenTVApi api) => api.Get<ProfileList>("/api/me/profiles");

    public static Task<OpenedProfile> OpenProfile(this WrenTVApi api, string id, string? pin) =>
        api.Post<OpenedProfile>($"/api/me/profiles/{id}/open", new { pin });

    public static Task CreateProfile(this WrenTVApi api, ProfileChange c) => api.Send(HttpMethod.Post, "/api/me/profiles", body: c);
    public static Task ChangeProfile(this WrenTVApi api, string id, ProfileChange c) => api.Send(HttpMethod.Patch, $"/api/me/profiles/{id}", body: c);
    public static Task DeleteProfile(this WrenTVApi api, string id) => api.Send(HttpMethod.Delete, $"/api/me/profiles/{id}");

    /// Takes the main profile's PIN away and opens it: ticket from signing in
    /// to the account again, or password for a username made on the server.
    public static Task<OpenedProfile> ResetMainPin(this WrenTVApi api, string? ticket, string? password) =>
        api.Post<OpenedProfile>("/api/me/profiles/reset-pin", new { ticket, password });

    /// The same server as someone else. It has a token source of its own, so
    /// what the last person's pages still send stays theirs.
    public static WrenTVApi Opening(this WrenTVApi api, string token) =>
        new(api.BaseUrl, api.Auth?.Opening(token) ?? new TokenSource(token));
}

public enum ProfileAsk { Who, Setup, Manage, Add, News, Edit, Open }

/// A page about profiles, over the whole app. Id is whose, for Edit and Open.
public sealed record ProfilePage(ProfileAsk Ask, string? Id = null);

/// The account's profiles, and the page about them that's open.
public sealed class ProfileStore
{
    public List<Profile> List { get; private set; } = [];
    public bool CanManage { get; private set; }
    /// The page that's open, the greeting or the list changed.
    public event Action? Changed;

    ProfilePage? page;
    public ProfilePage? Page
    {
        get => page;
        set { if (page == value) return; page = value; Changed?.Invoke(); }
    }

    /// Said above Who's watching, when something changed.
    public string? Note { get; set; }

    Profile? greeting;
    /// Just opened: greeted while their pages load.
    public Profile? Greeting
    {
        get => greeting;
        internal set { if (greeting == value) return; greeting = value; Changed?.Invoke(); }
    }

    /// Signed in, but nobody has said who's watching yet.
    public WrenTVApi? Waiting { get; internal set; }
    /// Where the open profile's token is kept.
    internal string Key { get; set; } = "";

    public Profile? Main => List.FirstOrDefault(p => p.Main);

    internal void Take(ProfileList l)
    {
        List = l.Profiles;
        CanManage = l.CanManage;
        Changed?.Invoke();
    }

    internal void Clear()
    {
        List = [];
        CanManage = false;
        Note = null;
        Waiting = null;
        greeting = null;
        page = null;
        Changed?.Invoke();
    }

    /// Ask who's watching each time the app opens, rather than going to the
    /// last one. Kept on this PC.
    public const string AskKey = "askWhosWatching";
    public static bool Asks => Store.Get<bool>(AskKey);
}

public sealed partial class AppState
{
    public ProfileStore Profiles { get; } = new();

    /// Who's watching. Null on a server from before profiles.
    public Profile? Profile => User is { } u ? Profiles.List.FirstOrDefault(p => p.Id == u.Id) : null;
    public string ViewerName => Profile?.Name ?? (User is { } u ? u.DisplayName.Length > 0 ? u.DisplayName : u.Username : "");
    public bool IsKids => Profile?.Kids == true;

    // Coming in

    /// Signed in: goes to the profile the token names, or asks who's watching.
    /// fresh when the token came from signing in just now, so it's the main
    /// profile's whoever is at the PC.
    async Task Arrive(WrenTVApi api, MeResponse me, string key, bool fresh)
    {
        Profiles.Key = key;
        if (Server?.Profiles == true)
        {
            try
            {
                var l = await api.Profiles();
                Profiles.Take(l);
                if (l.CanManage && l.Setup) { Wait(api, ProfileAsk.Setup); return; }
                var choice = l.Profiles.Count > 1 || l.Profiles.Any(p => p.HasPin);
                if (choice && (fresh || ProfileStore.Asks)) { Wait(api, ProfileAsk.Who); return; }
            }
            catch (Exception e)
            {
                // Never past a PIN just because the list didn't load.
                if (fresh || ProfileStore.Asks) { AccessIssue = e.Message; return; }
                if (me.Profile is { } p) Profiles.Take(new ProfileList { Profiles = [p] });
            }
        }
        else Profiles.Clear();
        await Admit(api, me);
    }

    void Wait(WrenTVApi api, ProfileAsk ask)
    {
        Profiles.Waiting = api;
        Profiles.Page = new(ask);
    }

    async Task Admit(WrenTVApi api, MeResponse me)
    {
        if (api.Auth is { } auth && await auth.Token() is { Length: > 0 } token && Store.GetSecret(Profiles.Key) != token)
            Store.SetSecret(Profiles.Key, token);
        Profiles.Waiting = null;
        Profiles.Note = null;
        Limits = me.Limits;
        AccessIssue = null;
        Downloads.Show(me.User.Id, Profiles.Main?.Id ?? me.User.Id, Profiles.List.Select(p => p.Id));
        SignedIn(api, me.User);
        // Told once that others can have their own.
        var told = "profilesNews:" + me.User.Id;
        var news = Profiles.CanManage && Profiles.List.Count == 1 && !Store.Get<bool>(told);
        if (news) Store.Set(told, true);
        Notify();
        Profiles.Page = news ? new(ProfileAsk.News) : null;
        PickAddress();
    }

    /// Goes in as the profile that's open but waiting, once it's set up.
    public async Task EnterWaitingProfile()
    {
        if (Profiles.Waiting is not { } api) { Profiles.Page = null; return; }
        var me = await api.Me();
        Store.Set("profilesNews:" + me.User.Id, true);
        await Admit(api, me);
    }

    // Switching

    /// The client for changing profiles: the open one's, or the waiting one's.
    WrenTVApi? ProfileApi => Profiles.Waiting ?? Api;

    public async Task OpenProfile(Profile p, string? pin = null)
    {
        if (ProfileApi is not { } old) return;
        await Become(await old.OpenProfile(p.Id, pin), old);
    }

    /// Goes to someone else's profile, asking for their PIN if they have one.
    public async void SwitchTo(Profile p)
    {
        if (p.Id == Profile?.Id) return;
        if (p.HasPin) { Profiles.Page = new(ProfileAsk.Open, p.Id); return; }
        try { await OpenProfile(p); }
        catch (WrenTVException e) when (e.PinRequired)
        {
            // It got one since the list was loaded.
            await RefreshProfiles();
            Profiles.Page = new(ProfileAsk.Open, p.Id);
        }
        catch (Exception e) { Say(e.Message); }
    }

    /// Opens the main profile to add or change the others, while the app is
    /// still asking who's watching.
    public async Task UnlockMainProfile(string? pin)
    {
        if (Profiles.Waiting is not { } old || Profiles.Main is not { } main) return;
        var r = await old.OpenProfile(main.Id, pin);
        var api = old.Opening(r.Token);
        Profiles.Waiting = api;
        Profiles.Take(await api.Profiles());
    }

    async Task Become(OpenedProfile r, WrenTVApi old)
    {
        var next = old.Opening(r.Token);
        var me = await next.Me();
        var list = await next.Profiles();
        ForgetViewer();
        Profiles.Take(list);
        Profiles.Greeting = r.Profile;
        await Admit(next, me);
        App.OnUi(async () =>
        {
            await Task.Delay(1100);
            if (Profiles.Greeting?.Id == r.Profile.Id) Profiles.Greeting = null;
        });
    }

    /// Removes the main profile's forgotten PIN and opens it, for whoever
    /// knows the account's password.
    public async Task ResetMainPin(string password)
    {
        if (ProfileApi is not { } old) return;
        if (old.Auth?.AccountSession is not { } session)
        {
            await Become(await old.ResetMainPin(null, password), old);
            return;
        }
        AccountSession fresh;
        try { fresh = await accountClient.SignIn(session.Email ?? "", password); }
        catch (WrenTVException e) when (e.Status == 400) { throw new WrenTVException("That password isn’t right.", 400); }
        var ticket = await accountClient.ServerTicket(Server?.ServerId ?? "", fresh.AccessToken);
        await Become(await old.ResetMainPin(ticket, null), old);
    }

    /// The open profile was deleted, here or on another device.
    async Task ProfileWasDeleted(WrenTVApi api)
    {
        Profiles.Greeting = null;
        ProfileList l;
        try { l = await api.Profiles(); } catch { return; }
        // Every page open at the time hears of it.
        if (Profiles.Waiting != null) return;
        Profiles.Take(l);
        Profiles.Note = "That profile was deleted on another device.";
        ForgetViewer();
        User = null;
        Api = null;
        Limits = null;
        Downloads.Disconnect();
        Profiles.Page = null;
        Wait(api, ProfileAsk.Who);
        Notify();
    }

    /// Nothing the last person's pages loaded is kept.
    void ForgetViewer()
    {
        events?.Cancel();
        picking?.Cancel();
        pendingRefresh?.Cancel();
        Libraries = [];
        ViewerLeft?.Invoke();
    }

    /// Someone else is about to watch: whatever plays stops.
    public event Action? ViewerLeft;

    // Changing them

    public async Task RefreshProfiles()
    {
        if (Server?.Profiles != true || ProfileApi is not { } api) return;
        ProfileList l;
        try { l = await api.Profiles(); } catch { return; }
        if (api != ProfileApi) return;
        Profiles.Take(l);
        if (Profile is { } me && Profiles.Waiting == null) Downloads.Show(me.Id, Profiles.Main?.Id ?? me.Id, l.Profiles.Select(p => p.Id));
    }

    /// Adds a profile, or changes the one with this ID.
    public async Task SaveProfile(string? id, ProfileChange change)
    {
        if (ProfileApi is not { } api) return;
        if (id != null) await api.ChangeProfile(id, change); else await api.CreateProfile(change);
        await RefreshProfiles();
    }

    public async Task DeleteProfile(string id)
    {
        if (ProfileApi is not { } api) return;
        await api.DeleteProfile(id);
        await RefreshProfiles();
    }
}
