using Microsoft.UI.Text;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using WrenTV.Core;

namespace WrenTV.UI;

/// The viewer's own catalogs: what they've added, and adding more from an
/// addon, a list site or a linked account.
sealed class CatalogsPage : Page
{
    const string HomeNote = "Turned off, a catalog leaves Home and stays under Collections. Change the order in Page layouts.";
    const string None_ = "Add one below. It becomes a row on your Home, and a page of its own.";
    const string About = "Paste a Stremio addon’s address, or a list from MDBList, Letterboxd, AniList or TMDB. Only you see what you add.";

    public override bool ReloadsOnRefresh => false;
    List<FoundCatalog> found = [];
    List<CatalogAccount>? accounts;
    readonly HashSet<string> adding = [];
    string address = "", note = "";
    bool finding;
    int turn;

    protected override async Task<UIElement> Build()
    {
        var api = State.Api!;
        List<MyCatalog> list;
        try { list = await api.MyCatalogs(); }
        catch (WrenTVException e) when (e.Status == 404) { throw new Exception("This server needs an update first. Ask its owner to install the newest Wren TV."); }
        if (accounts == null) try { accounts = await api.CatalogAccounts(); } catch { accounts = []; }
        var mine = ++turn;
        // Their titles are read in the background; the page follows.
        if (list.Any(c => c.Loading == true))
            App.OnUi(async () => { await Task.Delay(2000); if (IsLoaded && mine == turn) Reload(quiet: true); });

        var yours = list.Count > 0 ? list.Select(Row).ToArray() : [Kit.Setting("None yet", None_, null)];
        var box = Kit.Field("https://…", address, 40);
        Kit.Named(box, "Address");
        Button go = null!;
        void Ready() => go.IsEnabled = !finding && box.Text.Trim().Length > 0;
        async void Find()
        {
            if (finding || box.Text.Trim().Length == 0) return;
            address = box.Text.Trim();
            (finding, note) = (true, "");
            Reload(quiet: true);
            try
            {
                found = await api.FindCatalogs(address);
                if (found.Count == 0) note = "There are no catalogs at that address.";
            }
            catch (Exception e) { found = []; note = e.Message; }
            finding = false;
            Reload(quiet: true);
        }
        go = Kit.Soft(finding ? "Looking…" : "Find", Find);
        box.TextChanged += (_, _) => { address = box.Text; Ready(); };
        Kit.OnEnter(box, Find);
        Ready();
        var col = Narrow(780,
            Kit.Section("Yours", null, list.Count > 0 ? HomeNote : null, yours),
            Kit.Section("Add from an address", null, note.Length > 0 ? note : About, [Kit.Columns(10, (box, true), (go, false)), .. found.Select(Found)]));
        foreach (var a in accounts)
            col.Children.Add(Kit.Section($"From {a.Label}", null, null,
                a.Lists.Count > 0 ? [.. a.Lists.Select(Found)] : [Kit.Setting("No lists yet", a.Error ?? $"Lists you make on {a.Label} show up here.", null)]));
        return Scroll("My catalogs", col);
    }

    UIElement Row(MyCatalog c)
    {
        var api = State.Api!;
        var home = Kit.Switch($"Show {c.Name} on Home", c.ShowOnHome, on => Act(() => api.SetCatalog(c.Id, home: on)));
        Overlay.Tip(home, "Show on Home");
        Button more = null!;
        more = Kit.Round(Glyph.More, $"More for {c.Name}", () => Menu.Toggle(more, () =>
        [
            Menu.Row("Rename", () => Rename(c), glyph: Glyph.Edit),
            Menu.Row("Refresh", () => Act(() => api.RefreshCatalog(c.Id)), glyph: Glyph.Refresh),
            Menu.Divider(),
            Menu.Row("Remove", async () =>
            {
                if (await Overlay.Confirm($"Remove {c.Name}?", "Its row and page go. Your movies and shows aren’t touched.", "Remove"))
                    Act(async () => { await api.DeleteCatalog(c.Id); foreach (var f in found.Concat(accounts!.SelectMany(a => a.Lists)).Where(f => f.Name == c.Name)) f.Added = false; });
            }, glyph: Glyph.Delete, red: true),
        ]), 32, filled: false);
        return Kit.Setting(c.Name, c.Detail, Ui.Row(12, home, more));
    }

    UIElement Found(FoundCatalog f)
    {
        if (f.Added == true) return Kit.Setting(f.Name, f.About, Kit.Label(Glyph.Check, "Added"));
        var b = Kit.Named(Kit.Soft("Add", () =>
        {
            adding.Add(f.Key);
            Act(async () =>
            {
                try { await State.Api!.AddCatalogs(f); f.Added = true; } finally { adding.Remove(f.Key); }
            });
        }), $"Add {f.Name}");
        b.IsEnabled = !adding.Contains(f.Key);
        return Kit.Setting(f.Name, f.About, b);
    }

    void Rename(MyCatalog c)
    {
        var name = Kit.Field("Name", c.Name);
        Action close = null!;
        void Save()
        {
            var n = name.Text.Trim();
            close();
            if (n.Length > 0 && n != c.Name) Act(() => State.Api!.SetCatalog(c.Id, name: n));
        }
        Kit.OnEnter(name, Save);
        var row = Ui.Row(10, Kit.Glass("Cancel", () => close()), Kit.Primary("Save", Save));
        row.HorizontalAlignment = HorizontalAlignment.Right;
        close = Overlay.Sheet(Ui.Column(18, Ui.Title("Rename catalog", 20), name, row));
        name.SelectAll();
    }

    /// Does it, says when it can't, and lets Home know its rows changed.
    async void Act(Func<Task> f)
    {
        try { await f(); State.Bump(); } catch (Exception e) { State.Say(e.Message); }
        Reload(quiet: true);
    }
}
