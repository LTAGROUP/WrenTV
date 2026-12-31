using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using WrenTV.Core;

namespace WrenTV.UI;

/// Everything before the library: the Wren TV account, picking one of its
/// servers, or a server reached by address with its own sign-in.
sealed class SignInView : Grid
{
    static AppState State => App.State;

    /// Connecting by typing a server's address instead of through an account.
    bool byAddress;
    /// Signing in to an account server with a local username instead.
    bool useUsername;
    bool creating, busy;
    string address = "", username = "", email = "", name = "";
    string? error, notice, opening;
    readonly StackPanel middle = new() { HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center, Padding = new Thickness(0, 60, 0, 60) };

    public SignInView()
    {
        // The mark's own warmth, low in the window.
        Children.Add(new Border
        {
            IsHitTestVisible = false,
            Background = new RadialGradientBrush
            {
                Center = new(0.5, 1.15), GradientOrigin = new(0.5, 1.15), RadiusX = 0.6, RadiusY = 0.9,
                GradientStops = { new GradientStop { Color = Kit.Alpha(Tokens.Ember, 0.22), Offset = 0 }, new GradientStop { Color = Kit.Alpha(Tokens.Ember, 0), Offset = 1 } },
            },
        });
        Children.Add(new ScrollViewer { Content = middle, VerticalScrollBarVisibility = ScrollBarVisibility.Auto });
        if (State.ServerUrl is { } url && State.Account == null) { byAddress = true; address = url.AbsoluteUri; }
        Render();
        if (byAddress && State.Server == null) Loaded += (_, _) => Connect();
    }

    /// A server typed in by address has answered.
    bool Connected => byAddress && State.ServerUrl != null && State.Server != null;

    public void Render()
    {
        // An account server reached before the app knew of an account.
        if (State.ServerUrl != null && State.AccessIssue != null && State.AccountServers == null) byAddress = true;
        middle.Children.Clear();
        var brand = Ui.Asset("lockup.png", 46);
        brand.HorizontalAlignment = HorizontalAlignment.Center;
        brand.Margin = new Thickness(0, 0, 0, 34);
        middle.Children.Add(Kit.Named(brand, "Wren TV"));
        var form = Ui.Column(14);
        if (State.Account != null && !byAddress) Servers(form);
        else if (!byAddress) AccountForm(form);
        else if (!Connected) AddressForm(form);
        else ServerForm(form, State.Server!);
        if (error != null) form.Children.Add(Bad(error));
        middle.Children.Add(new Border
        {
            Child = form, Width = 440, Padding = new Thickness(30), CornerRadius = new CornerRadius(20), Background = Kit.Cream(0.05), BorderBrush = Kit.White(0.08), BorderThickness = new Thickness(1),
        });
        var links = Ui.Column(8);
        links.HorizontalAlignment = HorizontalAlignment.Center;
        links.Margin = new Thickness(0, 18, 0, 0);
        void Link(string text, Action f)
        {
            var b = Kit.Quiet(text, () => { error = null; notice = null; f(); Render(); });
            b.HorizontalAlignment = HorizontalAlignment.Center;
            links.Children.Add(b);
        }
        if (!byAddress) Link(State.Account != null ? "Connect by address instead" : "Connect to a server by address", () => byAddress = true);
        else if (!Connected) Link(State.Account != null ? "Back to your servers" : "Sign in with a Wren TV account instead", () => byAddress = false);
        else if (State.Server is { UsesAccounts: true } s && State.AccessIssue == null)
        {
            if (useUsername) Link("Sign in with a Wren TV account instead", () => useUsername = false);
            else if (s.LocalAccounts == true) Link("Have a username for this server? Sign in with it", () => useUsername = true);
        }
        // Downloads play offline, so they're reachable before connecting.
        if (State.Downloads.Items.Count > 0)
        {
            var n = State.Downloads.Items.Count(x => x.Status == DownloadStatus.Done);
            var b = Kit.Quiet("Watch downloads" + (n > 0 ? $" ({n})" : ""), () => App.Shell?.ShowDownloads(), Glyph.Download);
            b.HorizontalAlignment = HorizontalAlignment.Center;
            links.Children.Add(b);
        }
        middle.Children.Add(links);
    }

    static StackPanel Heading(string title, string? detail = null)
    {
        var p = Ui.Column(4, Ui.Title(title, 26));
        if (!string.IsNullOrEmpty(detail)) p.Children.Add(Ui.Secondary(detail, 14, 3));
        p.Margin = new Thickness(0, 0, 0, 6);
        return p;
    }

    static TextBlock Note(string text) => Ui.Secondary(text, 13.5, 8);
    static TextBlock Bad(string text) => Ui.Text(text, 13.5, color: new SolidColorBrush(Theme.Bad), maxLines: 6);

    /// The step's one main action, across the card.
    Button Wide(string title, Action f, Func<bool> ready, params Control[] fields)
    {
        var label = Kit.Label(null, title);
        if (busy) label.Children.Insert(0, new ProgressRing { IsActive = true, Width = 16, Height = 16, MinWidth = 0, MinHeight = 0, Foreground = new SolidColorBrush(Tokens.Ink) });
        var b = Kit.Wide(Kit.Button(label, f, Look.Primary));
        b.Margin = new Thickness(0, 4, 0, 0);
        void Check() => b.IsEnabled = !busy && ready();
        foreach (var c in fields)
        {
            if (c is TextBox t) t.TextChanged += (_, _) => Check();
            if (c is PasswordBox p) p.PasswordChanged += (_, _) => Check();
            Kit.OnEnter(c, () => { if (b.IsEnabled) f(); });
        }
        Check();
        return b;
    }

    /// Runs a step, with its error shown in the card.
    async void Run(Func<Task> work)
    {
        if (busy) return;
        busy = true;
        error = null;
        notice = null;
        middle.IsHitTestVisible = false;
        // Not drawn again until it's over: what was typed stays put.
        foreach (var b in Everything<Button>(middle)) b.IsEnabled = false;
        try { await work(); } catch (Exception e) { error = e.Message; }
        busy = false;
        opening = null;
        middle.IsHitTestVisible = true;
        if (IsLoaded) Render();
    }

    static IEnumerable<T> Everything<T>(DependencyObject e) where T : DependencyObject
    {
        for (var i = 0; i < VisualTreeHelper.GetChildrenCount(e); i++)
        {
            var c = VisualTreeHelper.GetChild(e, i);
            if (c is T t) yield return t;
            foreach (var x in Everything<T>(c)) yield return x;
        }
    }

    // Wren TV account

    void AccountForm(StackPanel form)
    {
        form.Children.Add(Heading(creating ? "Create your account" : "Sign in", creating ? "One Wren TV account works on every device." : "With your Wren TV account."));
        var fields = new List<Control>();
        if (creating)
        {
            var n = Kit.Field("Name", name);
            n.TextChanged += (_, _) => name = n.Text;
            fields.Add(n);
        }
        var mail = Kit.Field("Email", email);
        mail.InputScope = new Microsoft.UI.Xaml.Input.InputScope { Names = { new Microsoft.UI.Xaml.Input.InputScopeName(Microsoft.UI.Xaml.Input.InputScopeNameValue.EmailSmtpAddress) } };
        mail.TextChanged += (_, _) => email = mail.Text;
        var pass = Kit.Secret("Password");
        fields.Add(mail);
        fields.Add(pass);
        foreach (var f in fields) form.Children.Add(f);
        form.Children.Add(Wide(creating ? "Create account" : "Sign in", () => Run(async () =>
        {
            var e = email.Trim();
            var n = creating ? name.Trim() : null;
            // Signed in through a server typed in by address, or straight to the account.
            var ok = Connected ? await State.AccountSignIn(e, pass.Password, n) : await State.SignInToAccount(e, pass.Password, n);
            if (ok) return;
            notice = "Check your email to confirm your account, then sign in.";
            creating = false;
        }), () => email.Trim().Length > 0 && pass.Password.Length > 0 && (!creating || name.Trim().Length > 0), [.. fields]));
        if (notice != null) form.Children.Add(Note(notice));
        var other = Kit.Quiet(creating ? "Already have an account? Sign in" : "New to Wren TV? Create an account", () => { creating = !creating; error = null; notice = null; Render(); });
        other.HorizontalAlignment = HorizontalAlignment.Center;
        form.Children.Add(other);
    }

    // The account's servers

    void Servers(StackPanel form)
    {
        form.Children.Add(Kit.Columns(8, (Heading("Your servers", State.AccountEmail), true), (Kit.Round(Glyph.Refresh, "Refresh", () => _ = State.LoadAccountServers(), 34), false)));
        Invites(form);
        if (State.AccountServers is { } servers)
        {
            if (servers.Count == 0 && State.AccountInvites.Count == 0)
                form.Children.Add(Note($"No servers yet. Install Wren TV on a computer and claim it with this account, or ask a server’s owner to share it with {State.AccountEmail ?? "this email"}."));
            foreach (var s in servers)
            {
                var words = Ui.Column(2, Ui.Text(s.Name, 15, FontWeights.SemiBold), Ui.Secondary(Detail(s), 12.5));
                words.VerticalAlignment = VerticalAlignment.Center;
                var g = Kit.Columns(14, (Ui.Icon(Glyph.Server, 18, new SolidColorBrush(Tokens.EmberText)), false), (words, true),
                    (opening == s.Id ? Kit.Spinner(18) : Ui.Icon(Glyph.Right, 12, Theme.SecondaryText), false));
                g.Height = 64;
                g.Padding = new Thickness(16, 0, 16, 0);
                var box = new Border { Child = g, Background = Kit.Cream(0.06), CornerRadius = new CornerRadius(14) };
                var b = Kit.Named(Kit.Wide(Kit.Button(box, () => { opening = s.Id; Render(); Run(() => State.Open(s)); }, Look.Plain)), s.Name);
                b.CornerRadius = new CornerRadius(14);
                b.OnHover(h => box.Background = Kit.Cream(h ? 0.12 : 0.06));
                form.Children.Add(b);
            }
        }
        else if (State.AccountServersError is { } e) form.Children.Add(Bad(e));
        else { var s = Kit.Spinner(30); s.Margin = new Thickness(0, 18, 0, 18); form.Children.Add(s); }
        if (State.AccessIssue is { } issue) form.Children.Add(Note(issue));
        var leave = Kit.Soft("Sign out", State.SignOut);
        leave.HorizontalAlignment = HorizontalAlignment.Left;
        form.Children.Add(leave);
    }

    static string Detail(AccountServer s)
    {
        var whose = s.OwnerId == State.Account?.UserId ? "Yours" : "Shared with you";
        if (s.LastSeenAt is not { } seen) return whose + " · never online";
        var ago = DateTimeOffset.UtcNow - seen;
        if (ago < TimeSpan.FromMinutes(10)) return whose + " · online";
        var said = ago.TotalHours < 1 ? Core.Say.Count((int)ago.TotalMinutes, "minute") : ago.TotalDays < 1 ? Core.Say.Count((int)ago.TotalHours, "hour") : Core.Say.Count((int)ago.TotalDays, "day");
        return $"{whose} · seen {said} ago";
    }

    /// Servers other people want to share with the account. Nothing is added
    /// until an invite is accepted.
    void Invites(StackPanel form)
    {
        if (State.AccountInvites.Count == 0) return;
        form.Children.Add(Ui.Title("Invites", 17));
        form.Children.Add(Note("Only accept servers from people you know."));
        foreach (var i in State.AccountInvites)
        {
            var from = Ui.Column(2, Ui.Text(i.ServerName, 15, FontWeights.SemiBold), Ui.Secondary($"From {i.From}", 12.5, 2));
            var answer = Ui.Row(8, Kit.Button(Kit.Label(null, "Accept"), () => Run(() => State.Answer(i, true)), Look.PrimarySoft), Kit.Soft("Decline", () => Run(() => State.Answer(i, false))));
            form.Children.Add(new Border { Child = Ui.Column(12, from, answer), Padding = new Thickness(16), CornerRadius = new CornerRadius(14), Background = Kit.Cream(0.06) });
        }
    }

    // A server by address

    void AddressForm(StackPanel form)
    {
        form.Children.Add(Heading("Connect to a server", "Type its address on your network, or the one its owner gave you."));
        var field = Kit.Field("192.168.1.10:32500", address);
        field.TextChanged += (_, _) => address = field.Text;
        form.Children.Add(field);
        form.Children.Add(Wide("Connect", Connect, () => address.Trim().Length > 0, field));
    }

    void Connect() => Run(async () =>
    {
        try { await State.Connect(address); }
        catch (Exception e) { throw new WrenTVException("Couldn’t reach server: " + e.Message); }
    });

    void ServerForm(StackPanel form, ServerInfo server)
    {
        var name = Ui.Text(server.Name, 14, FontWeights.SemiBold);
        name.VerticalAlignment = VerticalAlignment.Center;
        var g = Kit.Columns(10, (Ui.Icon(Glyph.Server, 15, new SolidColorBrush(Tokens.EmberText)), false), (name, true), (Kit.Soft("Change", () => { error = null; useUsername = false; State.ForgetUnreachable(); }), false));
        form.Children.Add(new Border { Child = g, Height = 50, Padding = new Thickness(14, 0, 8, 0), CornerRadius = new CornerRadius(12), Background = Kit.Cream(0.06), Margin = new Thickness(0, 0, 0, 4) });
        if (State.AccessIssue is { } issue)
        {
            form.Children.Add(Heading("Not quite there", State.AccountEmail));
            form.Children.Add(Note(issue));
            Invites(form);
            form.Children.Add(Wide("Check again", () => Run(State.RetryAccess), () => true));
            var row = Ui.Row(8);
            if (server.SetupRequired && State.ServerUrl is { } url) row.Children.Add(Kit.Soft("Open in browser", () => Ui.Open(url)));
            if (State.Account != null) row.Children.Add(Kit.Soft("Other servers", () => { byAddress = false; State.SwitchServer(); }));
            row.Children.Add(Kit.Soft("Sign out", () => { byAddress = false; State.SignOut(); }));
            form.Children.Add(row);
        }
        else if (server.UsesAccounts && !useUsername) AccountForm(form);
        else
        {
            var owner = server.NeedsOwner;
            form.Children.Add(owner ? Heading("Create the owner account", "Whoever has it runs this server.") : Heading("Sign in", server.UsesAccounts ? "With the username the server’s admin gave you." : null));
            var user = Kit.Field("Username", username);
            user.TextChanged += (_, _) => username = user.Text;
            var pass = Kit.Secret("Password");
            form.Children.Add(user);
            form.Children.Add(pass);
            form.Children.Add(Wide(owner ? "Create account" : "Sign in", () => Run(() => State.Login(username.Trim(), pass.Password, owner)), () => username.Trim().Length > 0 && pass.Password.Length > 0, user, pass));
        }
    }
}
