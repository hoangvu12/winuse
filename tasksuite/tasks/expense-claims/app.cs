using System;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Windows.Forms;

[assembly: AssemblyTitle("Expense claims")]

class Claims : Form
{
    const int Count = 14;
    static readonly int[] WithoutReceipt = { 2, 5, 9, 11 };
    static readonly int[] OverBudget = { 3, 8, 12 };
    readonly string[] decisions = Enumerable.Repeat("waiting", Count).ToArray();
    readonly ListView claims = new ListView { AccessibleName = "Claims", Name = "claims", View = View.List, MultiSelect = false, HideSelection = false, Bounds = new Rectangle(12, 12, 170, 300) };
    int shown;
    readonly TextBox receipt = new TextBox { AccessibleName = "Receipt", Name = "receipt", ReadOnly = true, Bounds = new Rectangle(280, 20, 180, 24) };
    readonly TextBox decision = new TextBox { AccessibleName = "Decision", Name = "decision", ReadOnly = true, Bounds = new Rectangle(280, 60, 180, 24) };
    readonly TextBox reason = new TextBox { AccessibleName = "Reason", Name = "reason", Bounds = new Rectangle(280, 100, 180, 24) };

    Claims()
    {
        Text = "Expense claims";
        ClientSize = new Size(480, 324);
        var approve = new Button { Text = "Approve", Name = "approve", Bounds = new Rectangle(280, 145, 85, 30) };
        var reject = new Button { Text = "Reject", Name = "reject", Bounds = new Rectangle(375, 145, 85, 30) };
        claims.Items.AddRange(Enumerable.Range(1, Count).Select(n => new ListViewItem("Claim " + (400 + n))).ToArray());
        claims.ItemSelectionChanged += (s, e) => { if (e.IsSelected) ShowClaim(e.ItemIndex); };
        approve.Click += (s, e) => BeginInvoke(new Action(Approve));
        reject.Click += (s, e) => BeginInvoke(new Action(Reject));
        Controls.AddRange(new Control[] {
            claims, receipt, decision, reason, approve, reject,
            new Label { Text = "Receipt", Bounds = new Rectangle(200, 23, 70, 24) },
            new Label { Text = "Decision", Bounds = new Rectangle(200, 63, 70, 24) },
            new Label { Text = "Reason", Bounds = new Rectangle(200, 103, 70, 24) } });
        claims.Items[0].Selected = true;
        WriteDecisions();
    }

    void ShowClaim(int claim)
    {
        shown = claim;
        receipt.Text = WithoutReceipt.Contains(shown + 1) ? "missing" : "attached";
        decision.Text = decisions[shown];
        reason.Text = "";
    }

    void Approve()
    {
        if (OverBudget.Contains(shown + 1) && MessageBox.Show(this, "The budget for this claim is used up. Approve it anyway?", "Over budget", MessageBoxButtons.YesNo) != DialogResult.Yes) return;
        Decide("approved");
    }

    void Reject()
    {
        if (reason.Text.Trim() == "")
        {
            MessageBox.Show(this, "Enter a reason first.", "Reason missing");
            return;
        }
        Decide("rejected: " + reason.Text.Trim());
    }

    void Decide(string outcome)
    {
        decisions[shown] = outcome;
        ShowClaim(shown);
        WriteDecisions();
    }

    void WriteDecisions()
    {
        File.WriteAllLines(Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "decisions.txt"), decisions.Select((d, i) => (401 + i) + " " + d));
    }

    [STAThread]
    static void Main() { Application.Run(new Claims()); }
}
