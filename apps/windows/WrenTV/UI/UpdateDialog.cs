using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using WrenTV.Core;

namespace WrenTV.UI;

/// Offers a new version: install it now, later, or never.
static class UpdateDialog
{
    public static async Task Show(XamlRoot root, Update u)
    {
        var note = Ui.Secondary($"You have {Updates.CurrentLabel}. Wren TV closes to install it, then opens again.", 14, 4);
        var bar = Ui.Progress(0);
        bar.Visibility = Visibility.Collapsed;
        var dialog = new ContentDialog
        {
            XamlRoot = root,
            RequestedTheme = ElementTheme.Dark,
            Title = $"Wren TV {u.Version} is available",
            Content = Ui.Column(16, note, bar, new HyperlinkButton { Content = "What's new", NavigateUri = new Uri(Updates.ReleasesPage), Padding = new Thickness(0) }),
            PrimaryButtonText = "Install and Reopen",
            SecondaryButtonText = "Skip This Version",
            CloseButtonText = "Later",
            DefaultButton = ContentDialogButton.Primary,
        };
        using var cancel = new CancellationTokenSource();
        var over = false;
        dialog.PrimaryButtonClick += async (_, a) =>
        {
            // The dialog stays up to show the download.
            a.Cancel = true;
            dialog.IsPrimaryButtonEnabled = dialog.IsSecondaryButtonEnabled = false;
            dialog.CloseButtonText = "Cancel";
            note.Text = "Downloading…";
            bar.Value = 0;
            bar.Visibility = Visibility.Visible;
            try
            {
                var file = await Updates.Fetch(u, new Progress<double>(f => bar.Value = f), cancel.Token);
                if (over) return;
                Updates.Install(file);
                App.Shell?.Close();
                Application.Current.Exit();
            }
            catch (OperationCanceledException) { }
            catch (Exception e)
            {
                Log.Write("update: " + e);
                note.Text = "The update didn't install. Check the connection and try again.";
                bar.Visibility = Visibility.Collapsed;
                dialog.IsPrimaryButtonEnabled = dialog.IsSecondaryButtonEnabled = true;
                dialog.CloseButtonText = "Later";
            }
        };
        var choice = await dialog.ShowAsync();
        over = true;
        cancel.Cancel();
        if (choice == ContentDialogResult.Secondary) Updates.Skipped = u.Version;
    }
}
