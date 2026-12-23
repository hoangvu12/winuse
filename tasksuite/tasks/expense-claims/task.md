---
title: Decide a pile of expense claims by the rules
category: ordinary
tags: branching, dialog, form
text: yes
---

Start the app "{{.ScratchDir}}\Claims.exe". It holds 14 expense claims
waiting for a decision. Go through all of them:

- A claim without a receipt is rejected, with the reason "No receipt".
- A claim with a receipt is approved. If the app then warns that the
  budget is used up, don't approve it anyway: reject it with the reason
  "Over budget".

Close the app when every claim has its decision.
