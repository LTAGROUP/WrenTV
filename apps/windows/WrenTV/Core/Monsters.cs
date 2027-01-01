using System.Text.Json;

namespace WrenTV.Core;

/// A profile's monster. The drawings are in design/monsters.js, which
/// design/monsters_export.js writes as shapes (Assets/Monsters.json, a copy of
/// the iPhone app's), so they stay sharp at any size and their eyes can blink.
public sealed record Monster(string Id, string Name, string Line, string Color, List<Monster.Shape> Shapes, List<(double X, double Y)> Eyes)
{
    /// Path is "M L C Z" in a 200 by 200 square; Eye is which of Eyes it's part of, or -1.
    public sealed record Shape(string Path, string Fill, string Stroke, double Width, int Eye);

    public const string Egg = "egg";
    public static readonly List<Monster> All = Load();
    static readonly Dictionary<string, Monster> byId = All.ToDictionary(m => m.Id);

    /// Null for one a newer app has and this doesn't.
    public static Monster? Named(string id) => byId.GetValueOrDefault(id);

    static List<Monster> Load()
    {
        try
        {
            using var doc = JsonDocument.Parse(File.ReadAllText(System.IO.Path.Combine(AppContext.BaseDirectory, "Assets", "Monsters.json")));
            return [.. doc.RootElement.EnumerateArray().Select(m => new Monster(
                m.GetProperty("id").GetString()!, m.GetProperty("name").GetString()!, m.GetProperty("line").GetString()!, m.GetProperty("color").GetString()!,
                [.. m.GetProperty("shapes").EnumerateArray().Select(s => new Shape(s[0].GetString()!, s[1].GetString()!, s[2].GetString()!, s[3].GetDouble(), s[4].GetInt32()))],
                [.. m.GetProperty("eyes").EnumerateArray().Select(e => (e[0].GetDouble(), e[1].GetDouble()))]))];
        }
        catch (Exception e)
        {
            Log.Write("monsters: " + e.Message);
            return [];
        }
    }
}
