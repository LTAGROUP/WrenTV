using System.Net;
using System.Net.Sockets;

namespace WrenTV.Core;

/// Asks before a sign-in goes to an address that isn't encrypted. A yes is
/// remembered for that address; a no lasts until the app is opened again or
/// someone tries again. UI thread only.
sealed class PlainHttp
{
    public const string Refused = "This server's address isn't encrypted, so you weren't signed in. Ask its owner for an https:// address, or try again to connect anyway.";
    const string Saved = "plainHttpAllowed";

    /// Puts the question to whoever is there; the window sets it.
    public Func<string, Task<bool>>? Ask { get; set; }

    readonly HashSet<string> declined = [];
    readonly Dictionary<string, Task<bool>> asking = [];

    static readonly string[] HomeNames = [".local", ".localhost", ".lan", ".home", ".internal", ".home.arpa", ".ts.net"];

    /// Whether anything sent to this address could be read on the way: it's
    /// http://, and not on a home or Tailscale network.
    public static bool Exposed(Uri u)
    {
        if (u.Scheme != Uri.UriSchemeHttp) return false;
        var h = u.IdnHost.Trim('[', ']', '.').ToLowerInvariant();
        if (IPAddress.TryParse(h, out var ip))
        {
            if (ip.IsIPv4MappedToIPv6) ip = ip.MapToIPv4();
            if (IPAddress.IsLoopback(ip)) return false;
            var b = ip.GetAddressBytes();
            if (ip.AddressFamily == AddressFamily.InterNetworkV6) return !((b[0] & 0xfe) == 0xfc || ip.IsIPv6LinkLocal);
            return !(b[0] == 10 || (b[0] == 192 && b[1] == 168) || (b[0] == 169 && b[1] == 254)
                || (b[0] == 172 && b[1] is >= 16 and <= 31) || (b[0] == 100 && b[1] is >= 64 and <= 127));
        }
        // Names only a home network or Tailscale answers for.
        return h.Contains('.') && !HomeNames.Any(n => h.EndsWith(n, StringComparison.Ordinal));
    }

    /// True when a sign-in may be sent to this address. again asks even after
    /// a no: for something the person just did, not what the app does by itself.
    public async Task<bool> Allows(Uri url, bool again)
    {
        if (!Exposed(url)) return true;
        var key = $"{url.IdnHost}:{url.Port}".ToLowerInvariant();
        if (Store.Get<List<string>>(Saved)?.Contains(key) == true) return true;
        if (!again && declined.Contains(key)) return false;
        if (Ask is not { } ask) return false;
        if (asking.TryGetValue(key, out var already)) return await already;
        var question = ask(url.IdnHost);
        asking[key] = question;
        bool yes;
        try { yes = await question; }
        finally { asking.Remove(key); }
        if (yes)
        {
            declined.Remove(key);
            Store.Set(Saved, new List<string>(Store.Get<List<string>>(Saved) ?? []) { key });
        }
        else declined.Add(key);
        return yes;
    }
}
