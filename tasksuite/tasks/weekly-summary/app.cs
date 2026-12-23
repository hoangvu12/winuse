using System;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Windows.Forms;

[assembly: AssemblyTitle("Shop settings")]

class ShopSettings : Form
{
    readonly CheckBox[] options;

    ShopSettings()
    {
        Text = "Shop settings";
        ClientSize = new Size(320, 200);
        options = new[] { "Daily digest", "Weekly summary", "Product news", "Sounds" }
            .Select((name, i) => new CheckBox { Text = name, Name = name.Replace(" ", ""), Checked = i % 2 == 0, Bounds = new Rectangle(16, 12 + 32 * i, 280, 26) }).ToArray();
        var save = new Button { Text = "Save", Name = "save", Bounds = new Rectangle(16, 152, 100, 30) };
        var status = new Label { Name = "status", Bounds = new Rectangle(130, 158, 170, 24) };
        save.Click += (s, e) => { Write(); status.Text = "Saved"; };
        Controls.AddRange(options);
        Controls.AddRange(new Control[] { save, status });
        Write();
    }

    void Write()
    {
        File.WriteAllLines(Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "settings.txt"), options.Select(o => o.Text + "=" + (o.Checked ? "on" : "off")));
    }

    [STAThread]
    static void Main() { Application.Run(new ShopSettings()); }
}
