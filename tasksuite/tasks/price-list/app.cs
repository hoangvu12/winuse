using System;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Windows.Forms;

[assembly: AssemblyTitle("Price list")]

class PriceList : Form
{
    static readonly string[] Names = {
        "Apron", "Baking tray", "Bread knife", "Cake stand", "Cheese grater", "Colander", "Corkscrew", "Cutting board",
        "Egg timer", "Garlic press", "Gravy boat", "Ladle", "Measuring jug", "Mixing bowl", "Oven glove", "Pastry brush",
        "Pepper mill", "Pie dish", "Rolling pin", "Salad spinner", "Sieve", "Spatula", "Tea towel", "Whisk" };
    readonly string[] prices = Names.Select(n => "9.99").ToArray();
    readonly ListView products = new ListView { AccessibleName = "Products", Name = "products", View = View.List, MultiSelect = false, HideSelection = false, Bounds = new Rectangle(12, 12, 200, 380) };
    readonly TextBox cost = new TextBox { AccessibleName = "Cost", Name = "cost", ReadOnly = true, Bounds = new Rectangle(300, 40, 120, 24) };
    readonly TextBox price = new TextBox { AccessibleName = "Price", Name = "price", Bounds = new Rectangle(300, 80, 120, 24) };
    int shown;
    readonly Label status = new Label { Name = "status", Bounds = new Rectangle(230, 170, 230, 24) };

    PriceList()
    {
        Text = "Price list";
        ClientSize = new Size(480, 404);
        var save = new Button { Text = "Save price", Name = "save", Bounds = new Rectangle(300, 120, 120, 30) };
        products.Items.AddRange(Names.Select(n => new ListViewItem(n)).ToArray());
        products.ItemSelectionChanged += (s, e) => { if (e.IsSelected) ShowProduct(e.ItemIndex); };
        save.Click += (s, e) => SaveSelected();
        Controls.AddRange(new Control[] {
            products, cost, price, save, status,
            new Label { Text = "Cost", Bounds = new Rectangle(230, 43, 60, 24) },
            new Label { Text = "Price", Bounds = new Rectangle(230, 83, 60, 24) } });
        products.Items[0].Selected = true;
        WritePrices();
    }

    void ShowProduct(int product)
    {
        shown = product;
        int cents = 350 + 115 * (shown * 7 % Names.Length);
        cost.Text = (cents / 100m).ToString("0.00", CultureInfo.InvariantCulture);
        price.Text = prices[shown];
        status.Text = "";
    }

    void SaveSelected()
    {
        decimal value;
        if (!decimal.TryParse(price.Text, NumberStyles.AllowDecimalPoint, CultureInfo.InvariantCulture, out value))
        {
            status.Text = "Enter a price such as 12.50";
            return;
        }
        prices[shown] = value.ToString("0.00##", CultureInfo.InvariantCulture);
        price.Text = prices[shown];
        WritePrices();
        status.Text = "Saved " + Names[shown];
    }

    void WritePrices()
    {
        File.WriteAllLines(Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "prices.txt"), Names.Select((n, i) => n + "=" + prices[i]));
    }

    [STAThread]
    static void Main() { Application.Run(new PriceList()); }
}
