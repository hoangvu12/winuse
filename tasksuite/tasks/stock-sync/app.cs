using System;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Windows.Forms;

[assembly: AssemblyTitle("Stock sync")]

class StockSync : Form
{
    static readonly string[] Shops = { "North", "Harbour", "Airport" };
    static readonly int[] Seconds = { 7, 9, 12 };
    readonly string[] states = { "not synced", "not synced", "not synced" };
    readonly Button[] buttons;
    readonly Label[] labels;
    readonly Label published = new Label { Text = "Not published", Name = "published", Bounds = new Rectangle(150, 143, 220, 24) };
    readonly Timer timer = new Timer { Interval = 1000 };
    bool harbourFailed;
    int running, elapsed;

    StockSync()
    {
        Text = "Stock sync";
        ClientSize = new Size(400, 190);
        buttons = Shops.Select((shop, i) => new Button { Text = "Sync " + shop, Name = "sync" + shop, Bounds = new Rectangle(12, 12 + 40 * i, 120, 30) }).ToArray();
        labels = Shops.Select((shop, i) => new Label { Name = "state" + shop, Bounds = new Rectangle(150, 18 + 40 * i, 220, 24) }).ToArray();
        for (int i = 0; i < Shops.Length; i++)
        {
            int shop = i;
            buttons[i].Click += (s, e) => Start(shop);
            Show(i, "not synced");
        }
        var publish = new Button { Text = "Publish", Name = "publish", Bounds = new Rectangle(12, 137, 120, 30) };
        publish.Click += (s, e) => Publish();
        timer.Tick += (s, e) => Advance();
        Controls.AddRange(buttons);
        Controls.AddRange(labels);
        Controls.AddRange(new Control[] { publish, published });
    }

    void Show(int shop, string state)
    {
        states[shop] = state;
        labels[shop].Text = Shops[shop] + ": " + state;
    }

    void Start(int shop)
    {
        running = shop;
        elapsed = 0;
        foreach (var button in buttons) button.Enabled = false;
        Show(shop, "syncing 0%");
        timer.Start();
    }

    void Advance()
    {
        elapsed++;
        bool fails = Shops[running] == "Harbour" && !harbourFailed;
        if (fails && elapsed == 5) harbourFailed = true;
        else if (elapsed < Seconds[running])
        {
            Show(running, "syncing " + 100 * elapsed / Seconds[running] + "%");
            return;
        }
        timer.Stop();
        Show(running, fails ? "failed" : "synced");
        foreach (var button in buttons) button.Enabled = true;
    }

    void Publish()
    {
        published.Text = "Published";
        File.AppendAllText(Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "published.txt"), string.Join(", ", labels.Select(l => l.Text)) + Environment.NewLine);
    }

    [STAThread]
    static void Main() { Application.Run(new StockSync()); }
}
