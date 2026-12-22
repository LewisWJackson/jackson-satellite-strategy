# Jackson Satellite Strategy

[Open the setup page](https://lewiswjackson.com/investing/satellite)

Click **Install Strategy** once. Sign in or create an account in the Coinbase tab. In the Claude desktop app, look for a new **Code** session. Check the message, then press **Enter**. Claude Code reads [the eight-stage guide](INSTALL.md) and asks before changing your computer.

If the browser blocks a destination, use the links on the setup page to reopen it. If Claude Code opens without the message, use **Copy setup message**. If you only have Claude on the web, you can read the guide there. Running commands on your computer requires a local session.

## What gets installed

The [source folder](dashboard) contains the local dashboard and the [strategy settings](dashboard/strategy.json). Claude Code can build the dashboard here using Git and Go 1.24 or newer. On Mac, the build also needs Apple Command Line Tools. You can open the dashboard without a trading key. Its optional Coinbase integration requires Node.js 22 or newer.

You can leave the old **Install Strategy** app closed. This setup uses the source in this repository. If macOS displays a warning, follow [Apple’s guidance](https://support.apple.com/en-us/102445). Keep your computer’s security settings in place.

## What the signal measures

The dashboard compares two eligible readings of [Pelyr’s Cushing storage index](https://pelyr.com/research/oil-storage/). A fall gives a buy signal and a rise gives a sell signal. Missing, stale or unchanged readings give no entry. The ordinary entry window is Monday at 9:30 am New York time. The usual target exit is Tuesday at 4 pm.

The research compared signals with USO shares. The dashboard targets [Coinbase Nano WTI crude oil futures](https://assets.ctfassets.net/k3n74unfin40/5DLN7V2lwzbfNJzVSjGknW/2075fe1578869c160de6b5b9b569fa4e/nano_Crude_Oil_Spec.pdf). Actual fills and returns on that instrument are unverified.

## Research preview

Trading starts off. The dashboard can place real orders if the owner enables it. Futures carry substantial loss risk. There is no verified publisher signature. Keep real credentials out of this preview. We have yet to confirm automated commercial use of the feed and account-specific eligibility. Coinbase is an integration. Coinbase does not sponsor or endorse this project.

[Verification and prerequisites](VERIFY.md) · [Original Claude Code script](prompts/ONE-SHOT-CLAUDE-CODE.md) · [Bundled Coinbase CLI license](dashboard/thirdparty/LICENSE.coinbase)

The original script is retained for comparison. Use **INSTALL.md** for this release. It describes the source build, replaces the old launcher instructions and corrects the draft’s signature and account-permission wording.
