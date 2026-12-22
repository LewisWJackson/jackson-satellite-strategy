# Jackson Satellite Strategy

**Copy the message below into Claude Code or Codex on your computer. Press Enter.** Enable Chrome access if your assistant asks. The same message resumes an existing installation.

```text
Install or resume Lewis Jackson’s Cushing radar strategy v0.1.1 on my computer. Guide me one action at a time.

Read the full setup guide from this exact GitHub revision:

https://raw.githubusercontent.com/LewisWJackson/jackson-satellite-strategy/f655d80fce5a5a65d1c9fa23758a01ed563db096/INSTALL.md

Verify the file’s SHA-256 against f81349ee49c7e2183ddbb0a9031b08d4b883f862accc21899fbf6f4de881e72c. Use only that revision. Stop on a mismatch.

Begin at Stage 1. After my approval, use my authorised Chrome controls to prepare the Coinbase key form. Stop before generating the key. I’ll sign in, create the key, select the JSON in my local dashboard and choose whether to trade. Never read my secrets or place orders.
```

[Read the setup guide](https://github.com/LewisWJackson/jackson-satellite-strategy/blob/f655d80fce5a5a65d1c9fa23758a01ed563db096/INSTALL.md) · [View the pinned source](https://github.com/LewisWJackson/jackson-satellite-strategy/tree/f655d80fce5a5a65d1c9fa23758a01ed563db096/dashboard)

## What happens next

You can also start with [Install Strategy](https://lewiswjackson.com/investing/satellite). The button requests Chrome for Coinbase and a new Claude Code session with the same message. You only need to use one of these routes.

1. **Start setup.** The assistant checks your computer and builds the dashboard. It can also resume a running 0.1.0 or 0.1.1 installation without replacing it.
2. **Review the Coinbase form.** When Chrome access is available, the assistant prepares the new key form and stops. Check the name, Default portfolio, View and Trade only, Transfer off and ECDSA. You sign in privately, create the key, finish verification and choose **Download API key**.
3. **Choose your file.** In the local dashboard click **Choose JSON file and connect**. The app checks permissions and futures access, then stores the key using your operating system. On 0.1.0 click **Link trading account**, choose the file, confirm and click **Save and connect**. Never send the file to chat.
4. **Choose your exposure.** Review the amount, fees and margin. Only you can turn on recurring orders with **Start Live**. Connecting alone leaves trading off.

If your app blocks a link, open [Coinbase](https://www.coinbase.com/home) in Chrome. For a missing draft, use **Copy setup message** on the website. Browser control depends on the client, permissions and site. If it’s unavailable, the dashboard shows the [key settings](https://portal.cdp.coinbase.com/api-keys/secret) under **Need a key?**. [Coinbase’s instructions](https://docs.cdp.coinbase.com/coinbase-app/authentication-authorization/api-key-authentication) explain the form.

## What gets installed

The [source folder](dashboard) contains the local dashboard and the [strategy settings](dashboard/strategy.json). Claude Code can build the dashboard here using Git and Go 1.24 or newer. On Mac, the build also needs Apple Command Line Tools. You can open the dashboard without a trading key. Its optional Coinbase integration requires Node.js 22 or newer.

You can leave the old **Install Strategy** app closed. This setup uses the source in this repository. If macOS displays a warning, follow [Apple’s guidance](https://support.apple.com/en-us/102445). Keep your computer’s security settings in place.

## What the signal measures

The dashboard compares two eligible readings of [Pelyr’s Cushing storage index](https://pelyr.com/research/oil-storage/). A fall gives a buy signal and a rise gives a sell signal. Missing, stale or unchanged readings give no entry. The ordinary entry window is Monday at 9:30 am New York time. The usual target exit is Tuesday at 4 pm.

The research compared signals with USO shares. The dashboard targets [Coinbase Nano WTI crude oil futures](https://assets.ctfassets.net/k3n74unfin40/5DLN7V2lwzbfNJzVSjGknW/2075fe1578869c160de6b5b9b569fa4e/nano_Crude_Oil_Spec.pdf). Actual fills and returns on that instrument are unverified.

## Research preview

Trading starts off. The dashboard can place real orders if the owner enables it. Futures carry substantial loss risk. There is no verified publisher signature. Only the owner handles credentials, in the local dashboard. Never send keys to a chat. Account eligibility depends on the viewer. Coinbase is an integration. Coinbase does not sponsor or endorse this project.

Each running dashboard requests the free Cushing CSV directly from Pelyr every 30 minutes and retries sooner after an error. Pelyr’s [oil research page](https://pelyr.com/research/oil-storage/) offers downloads. Its [data licence](https://pelyr.com/pelyr-data-license) describes vessel data and does not clearly specify commercial permissions or polling limits for this index.

[Verification and prerequisites](VERIFY.md) · [Original Claude Code script](prompts/ONE-SHOT-CLAUDE-CODE.md) · [Bundled Coinbase CLI license](dashboard/thirdparty/LICENSE.coinbase)

The original script is retained for comparison. Use **INSTALL.md** for this release. It describes the source build, replaces the old launcher instructions and corrects the draft’s signature and account-permission wording.
