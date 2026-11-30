<p align="center">
  <img src="docs/images/svalbard_banner.png" alt="An Arctic explorer holds a USB drive that projects a map, a botanical study, and a waterwheel drawing beneath the aurora." width="100%">
</p>

# Svalbard

**An offline library, atlas and local AI assistant on one USB drive.**

Svalbard fills a drive with what you would want at hand when the internet is gone: encyclopaedias, medical and repair references, survival manuals, maps, textbooks, programming docs, tools, and a local language model that can search all of it for you. You build the drive while you're online. After that, plug it into a Mac or Linux computer and everything works without a connection.

> **Alpha (v0.13.0).** Svalbard is under active development. Presets, datasets and curation still change, so expect rough edges.

<p align="center">
  <img src="docs/images/atlas-cover.webp" alt="The Svalbard atlas front page: a topographic map of the Svalbard archipelago beside an index of seven collections, from Reading room to Settings." width="100%">
</p>

Double-click **Svalbard.app** on the drive and the atlas opens in your browser. Everything on the drive is filed in seven collections: the **Reading room**, the **Atlas**, **Instruments**, **Intelligence**, **Libraries**, **Tools** and **Settings**. Readers, maps and models start on demand when you open them.

## What you can do with it

- **Read.** Wikipedia, WikiMed, iFixit, Stack Exchange, Project Gutenberg, army field manuals, Khan Academy and hundreds more, in a reading view built for long pages.
- **Search everything at once.** One search covers the indexed articles and every page of the drive's PDFs, and opens each result at the right page. Turn on meaning search to also find passages that say the same thing in other words.
- **Find your way.** Topographic maps and OpenStreetMap basemaps with overlays such as public water posts, protected areas, rivers and flood-risk zones. Search about 800 000 Finnish place names, pin your own places, plan routes on foot, by bike or by car, and print true-scale maps, all with no connection.
- **Ask.** A local model searches the archives, reads the pages it finds and names them in its answer.
- **Make things.** The assistant writes calculators, charts, maps, CAD parts and ESP32 firmware into the drive's `workspace/` folder, using JavaScript libraries and toolchains already on the drive.
- **Use the tools.** CyberChef, draw.io, JSCAD, miniPaint, SQLiteViz, DuckDB, a terminal coding agent and a notebook wiki, all running from the stick.
- **Share it.** Serve the drive over the local network so phones and other computers nearby can read it too.
- **Bring your own.** Add your own PDFs (car manuals, house papers, course notes) and they're indexed alongside everything else.

<table>
  <tr>
    <td width="50%"><img src="docs/images/atlas-search.webp" alt="Search the vault: results for 'purify water' from Stack Exchange, Appropedia, Wikibooks and army survival manuals."></td>
    <td width="50%"><img src="docs/images/atlas-reader.webp" alt="The reading view showing the Stack Exchange question 'What is the safest way to purify water?' and its accepted answer."></td>
  </tr>
  <tr>
    <td><em>One search across Stack Exchange, Appropedia, Wikipedia and PDF field manuals.</em></td>
    <td><em>Results open in a calm reading view, with the archive's own search beside it.</em></td>
  </tr>
</table>

<p align="center">
  <img src="docs/images/atlas-map.webp" alt="The Atlas showing the National Land Survey of Finland topographic map of Helsinki and Espoo, with public water posts and protected areas switched on." width="100%">
  <br><em>The Atlas: the National Land Survey topographic map around Helsinki, with HSY's public water posts and SYKE's protected areas switched on.</em>
</p>

## What goes on a drive

Each item on a drive comes from a **recipe**: a short YAML file that says where to get something, how to build it and how to check it. The catalog has over 300 of them.

| Kind | Examples |
|---|---|
| **Reference archives** (198) | Wikipedia in several sizes and languages, WikiMed, WikEM, MedlinePlus, iFixit, Appropedia, CD3WD, Survivor Library, Low-tech Magazine, Project Gutenberg, 39 Stack Exchange sites, LibreTexts, Khan Academy, PhET simulations, TED talk collections, army and NASA manuals, 27 DevDocs sets, the Arch and Gentoo wikis |
| **Maps** (28) | OpenStreetMap basemaps, Natural Earth, the National Land Survey of Finland topographic map and its national parks, Finnish place names, offline routing for Uusimaa or all of Finland, and Finnish overlays for water posts, protected areas, groundwater, rivers, salmon streams, flood risk, foraging habitats and outdoor recreation |
| **Local models** (20) | Qwen, Gemma, Inkling and MiniCPM from 0.8B to 35B parameters, grouped to fit 8, 16, 24 or 64 GB of memory, plus embedding models for meaning search |
| **Apps** (9) | Open WebUI, the pi, OpenCode, Goose and omp agents, the SilverBullet wiki, Ghidra, hashcat and the atlas launcher |
| **Tools** (61) | Kiwix, llama.cpp, ripgrep, DuckDB, SQLite, jq, CyberChef, draw.io, JSCAD, miniPaint, a full offline PlatformIO and ESP-IDF toolchain for ESP32, and a security kit with nmap, nuclei, ffuf, sqlmap and friends |
| **Datasets** (6) | Fimea's Finnish medicine registry, MITRE ATT&CK, Exploit-DB, SecLists |
| **Libraries and skills** | Pinned Chart.js, D3, Three.js, JSCAD and MapLibre bundles, and tested procedures the assistant follows for dashboards, maps, diagrams, CAD, slides, spreadsheets, PDFs, Word files, research and firmware |
| **Your own** | Collections of your PDFs and EPUBs, from links, files or whole folders |

You don't pick from 300 items by hand. **Presets** bundle them by drive size, from a 2 GB bug-out kit to a 2 TB everything-drive, in a region-neutral `default` line and a `finland` line with Finnish-language sources and Finnish maps. Behind the presets, **packs** group recipes by what they make possible: survival and medical, homesteading, engineering, communications, computing, sciences, cybersecurity, ESP32 development and local AI sized to your computer's memory. Start from a preset, then add or remove whatever you like.

## Ask the drive

The assistant runs on your own computer and answers from what is on the drive. It searches the archives and your documents, reads the pages it finds and names them, so you can check an answer against its source before you act on it.

Say a storm took out the water and power for three days, the tap water has just come back brown, and there is no way to look up a boil notice. This is the drive's small local model (Qwen3.5 4B in pi, on a laptop with no network), with its answer shortened:

> **You:** The tap water just came back brown and smells odd. How do I make it safe to drink with what's in the house? Search the drive first and tell me which pages you used.
>
> **Assistant:** Flush your pipes. Turn on the faucet at the highest point in your home first to let air into the plumbing, then run water from the lowest faucet until it runs clear. If the water remains brown or smelly, bring it to a rolling boil for at least 1 full minute, or use liquid household bleach that is 5.25–8.25% chlorine, without perfumes or dyes: 5 drops for 1 quart (1 liter), ¼ teaspoon for 1 gallon. Mix thoroughly and let it stand for at least 60 minutes. […]
>
> **Pages used:** DOH Pub 821-031 (Washington State Dept. of Health), water treatment guidelines with bleach dosage table. […]

The dose table matches the Department of Health page in the post-disaster guides. Two other lines don't: the answer gives four drops per gallon for stored water where the page says two, and it guesses why no boil notice was issued. A small model misreads pages now and then, which is why it names them.

Other questions a typical drive answers:

> Car won't start. Old Toyota, petrol engine, the starter just clicks.

> What should I put on a mild burn?

> When should I plant potatoes in southern Finland, and how deep?

> What tyre pressure does the manual for my 2012 Corolla give for a full load?

The last question needs your car's manual on the drive: add it as one of [your own documents](#your-own-documents). The first-aid material is reference, not medical advice.

## Make something

The assistant can also write things and save them in the drive's `workspace/` folder.

> My cabin has a 200 W solar panel and a 100 Ah 12 V battery. Make me a page where I enter what I plug in and for how many hours a day, and it tells me whether the battery lasts the weekend. Take the numbers from the solar pages on the drive.

> Write a JSCAD model of a wall bracket for a 25 mm pipe, 4 mm thick, with two screw holes, so I can export an STL.

> Write ESP32 firmware that reads a soil-moisture sensor on pin 34 every ten minutes and switches the pump relay on pin 26 when the soil is dry. Make it a PlatformIO project.

The calculator is one HTML file that opens in any browser. JSCAD runs from the drive. The firmware builds offline with the PlatformIO toolchain in the `esp32-dev` pack (`./run embedded`); flashing needs the board plugged in.

With the AI clients come **skills**: short, tested procedures the assistant finds with `skill_search` and follows step by step. `svalbard-drive html pack` bundles a page and its libraries into one file that opens offline by double-click.

## Get started

### Install

Download the host binary for your Mac or Linux computer from [Releases](https://github.com/pkronstrom/svalbard/releases), extract it, and put `svalbard` on your path. The macOS binaries are not signed yet: if macOS refuses to open one you downloaded in a browser, run `xattr -d com.apple.quarantine svalbard` once. To build from a checkout with Go installed, run `make build` and use `bin/svalbard`. Recipes that build tools, including the optional Open WebUI install, use Docker during preparation.

### Prepare the drive

Run `svalbard launch`. It opens the Assembly Room, a page on your computer for building and keeping drives. It keeps running in the background so downloads carry on after you close the tab; **Close the Assembly Room** on the page stops it.

1. **Choose a destination.** Pick a mounted drive or a folder, and the computers you'll use it on. A USB stick works best formatted as exFAT with small (4 KB) clusters.
2. **Choose the contents.** Start from the edition for your drive's size, then search the catalogue and add or remove recipes. Each one says what it is, what it needs, its license and its size before you tick it, and the page shows whether the selection fits. To ask questions, add Open WebUI and a model that fits your computer's memory; Qwen3.5 4B runs on an 8 GB machine.
3. **Create and download while online.** Nothing is written until you review it. Downloads run in the background with a bar for each item, then the drive is indexed for search. Meaning search and speech-to-text for videos are off until you turn them on, and the Search page says what each covers and how long it takes before you do. The drive keeps your selection and a record of what was installed, so you can open it again later to update it, add or remove items, or save a selection to apply another time.

<img src="docs/images/assembly-recipes.webp" alt="The Assembly Room's recipe page for a new Explorer vault: a search for 'water' lists matching recipes grouped by collection, with Water sourcing, purification, and safety reference opened to show its kind, the kiwix-serve it needs, the editions that include it, its license and size." width="100%">

### Or in the terminal

`svalbard init` walks the same steps as a guided setup in the terminal, and `svalbard` alone opens a dashboard for an existing drive. `svalbard add`, `remove`, `plan`, `apply` and `update` do each step on its own, for scripts.

<img src="docs/images/demo.gif" alt="Terminal setup wizard for choosing a vault and its contents" width="100%">

### Use it offline

- **Atlas:** double-click **Svalbard.app** on macOS or **Svalbard.desktop** on Linux. A menu bar or tray icon lets you start and stop services, and unmount the drive safely when you're done. **Close Svalbard** in the atlas stops it too. [Launcher guide](docs/web-launcher.md)
- **Terminal:** run `./run` in the drive folder for a keyboard-driven menu with the same library, search, maps, chat and tools.
- **Phone or tablet:** use the share action to serve the drive on your local network, or open the ZIM files directly in a Kiwix app.

For browser chat, choose **Open WebUI** under **Intelligence**. The drive starts the model and its vault tools locally and opens the chat. Small models answer better when you ask them to search first and read the pages they found before they answer.

## Go further

### Your own documents

List your own PDFs in a collection file under `~/.config/svalbard/recipes/`: links, single files or whole folders. Add the collection like any recipe. Svalbard copies the documents into the drive's `books/` folder and indexes every page, so search and the assistant can find, read and cite them. The drive keeps a copy of the collection file, so you can update it from another computer. [Document collections](docs/usage.md#your-own-documents)

### Custom presets

To repeat a setup, copy a built-in preset with `svalbard preset copy default-32 my-field-kit`, edit the YAML under `~/.config/svalbard/presets/`, and pick it in the wizard. [Presets and imports](docs/usage.md)

### Bring your own agent

Give your agent the drive path, a storage budget and the subjects you need, and let it drive the `svalbard` CLI: `plan` and `status` both speak `--json`. On a prepared drive, clients such as OpenCode and Goose can use Svalbard's MCP tools to search and read the archives. [Command reference and vault layout](docs/usage.md)

## Where this is going

The goal is a drive you can hand to someone, or keep in a drawer for years, that just works: every pack usable end to end from the stick, simple to update from the catalog when you're back online, and easy to add to or trim later. Still planned: changing a drive's contents from the atlas itself. Windows is not supported yet.

## License

Svalbard is licensed under [GPL-3.0](LICENSE). The archives, tools and models you choose keep their own licenses. Map data in the screenshots © National Land Survey of Finland, Helsinki Region Environmental Services (HSY) and Finnish Environment Institute (SYKE), CC BY 4.0.
