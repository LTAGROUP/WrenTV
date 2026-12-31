namespace WrenTV.Core;

/// A list the viewer put on their own pages, from an addon, a list site or
/// an account they linked. Nobody else sees it.
public sealed class MyCatalog
{
    public string Id { get; set; } = "";
    public string Name { get; set; } = "";
    /// Where it comes from: "MDBList", or an addon's address.
    public string From { get; set; } = "";
    public bool ShowOnHome { get; set; }
    public int Titles { get; set; }
    /// Its titles are being read for the first time.
    public bool? Loading { get; set; }
    public string? Error { get; set; }

    public string Detail => $"{From} · {(!string.IsNullOrEmpty(Error) ? Error : Loading == true ? "Reading its titles…" : Say.Count(Titles, "title"))}";
}

/// Something that can be added.
public sealed class FoundCatalog
{
    public string Source { get; set; } = "";
    public string? Ref { get; set; }
    public int? SourceId { get; set; }
    public string Name { get; set; } = "";
    /// Tells ones of the same name apart ("Movies").
    public string? Detail { get; set; }
    public int? Count { get; set; }
    public bool? Added { get; set; }

    [System.Text.Json.Serialization.JsonIgnore] public string Key => $"{Source}|{Ref}|{SourceId ?? 0}";
    [System.Text.Json.Serialization.JsonIgnore]
    public string About => string.Join(" · ", new[] { Detail, Count is > 0 and var n ? Say.Count(n, "title") : null }.Where(s => !string.IsNullOrEmpty(s)));
}

/// A linked account, and the lists it has.
public sealed class CatalogAccount
{
    public string Tracker { get; set; } = "";
    public string Label { get; set; } = "";
    public List<FoundCatalog> Lists { get; set; } = [];
    public string? Error { get; set; }
}

public static class CatalogCalls
{
    sealed class Mine { public List<MyCatalog> Catalogs { get; set; } = []; }
    sealed class Found { public List<FoundCatalog> Catalogs { get; set; } = []; }
    sealed class Linked { public List<CatalogAccount> Accounts { get; set; } = []; }

    public static async Task<List<MyCatalog>> MyCatalogs(this WrenTVApi api) => (await api.Get<Mine>("/api/me/catalogs")).Catalogs;
    public static async Task<List<MyCatalog>> AddCatalogs(this WrenTVApi api, params FoundCatalog[] c) =>
        (await api.Post<Mine>("/api/me/catalogs", new { catalogs = c })).Catalogs;
    public static async Task<List<FoundCatalog>> FindCatalogs(this WrenTVApi api, string url) =>
        (await api.Post<Found>("/api/me/catalogs/find", new { url }, TimeSpan.FromSeconds(60))).Catalogs;
    public static async Task<List<CatalogAccount>> CatalogAccounts(this WrenTVApi api) => (await api.Get<Linked>("/api/me/catalogs/lists")).Accounts;
    public static Task SetCatalog(this WrenTVApi api, string id, string? name = null, bool? home = null) =>
        api.Send(HttpMethod.Patch, $"/api/me/catalogs/{id}", body: new { name, showOnHome = home });
    public static Task RefreshCatalog(this WrenTVApi api, string id) => api.Send(HttpMethod.Post, $"/api/me/catalogs/{id}/refresh");
    public static Task DeleteCatalog(this WrenTVApi api, string id) => api.Send(HttpMethod.Delete, $"/api/me/catalogs/{id}");
}
