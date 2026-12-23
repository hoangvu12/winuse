---
title: Sync three shops, retry what fails, then publish
category: ordinary
tags: waiting, retry
text: yes
---

Start the app "{{.ScratchDir}}\StockSync.exe". Sync the stock of all
three shops, one after the other. A sync takes a while, and now and then
one fails: run that one again until it succeeds.

Publish the stock list once, when all three shops are synced, and then
close the app.
