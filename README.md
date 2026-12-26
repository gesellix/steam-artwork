# steam-artwork

Adds a non-Steam app to the Steam library, with all of its artwork. Made for the
Steam Deck.

It asks for the images, checks them, and makes a package for the Deck. There, one
script puts everything where it belongs. The Deck needs no other software for it.

Inspired by, and based on the artwork sizes of,
[Steam Deck Tips: How to Add a Non-Steam App With All Artwork, a Complete Guide](https://www.planetsuj.com/blog/steam-deck-tips-how-to-add-a-non-steam-app-with-all-artwork-a-complete-guide)
by Planet Suj. The guide does the same by hand, and shows where Steam uses each
image.

## Artwork

PNG or JPEG:

| Image     | Size                   | Where Steam shows it                         | Hint                                    |
|-----------|------------------------|----------------------------------------------|-----------------------------------------|
| icon      | 256x256                | next to the name in the library list         | picture only                            |
| banner    | 1920x620 or 3840x1240  | background of the app's page                 | picture only                            |
| title     | about 876x170          | on top of the banner                         | logo or name, transparent background    |
| thumbnail | 600x900                | cover in the library                         | with the app's name                     |
| splash    | 920x430                | cover of the app played last                 | with the app's name                     |

[SteamGridDB](https://www.steamgriddb.com) has images for many apps. None of them is
required, Steam shows a placeholder for a missing one.

## Build

With Go 1.27 or later:

```sh
make build
```

This makes `bin/steam-artwork` for your computer, and
`bin/steam-artwork-linux-amd64`, which goes into the packages. Keep both in the same
folder.

## Use

### 1. Prepare

```sh
steam-artwork prepare spotify
```

It asks for the app and the images, and collects them in the folder `spotify`. Run it
again to change something. `steam-artwork check spotify` only checks the folder.

The app can be

- a Flatpak from Discover, such as Spotify,
- another program which is already on the Deck,
- or your own program, which then becomes a part of the package.

### 2. Pack

```sh
steam-artwork pack spotify
```

This writes `spotify-steam.tar.gz`. Copy it to the Deck, for example with a USB stick
or `scp`.

### 3. Install on the Deck

Switch to Desktop Mode, exit Steam, and open a terminal (Konsole):

```sh
tar xzf spotify-steam.tar.gz
./spotify-steam/install.sh -dry-run   # only shows what would change
./spotify-steam/install.sh
```

Then start Steam again. Steam has to be closed during the installation, because it
overwrites its list of apps.

You can also run `prepare` and `install` directly on the Deck, with
`steam-artwork-linux-amd64`.

## An app which is already in the library

An app with the same name gets the new artwork and otherwise stays as it is: its ID,
its play time, and how it starts. `-update-launch` changes how it starts, too.

If the name differs, or if it is there several times, find its ID with
`steam-artwork list` and pass it with `-appid`.

## Undo

Before replacing files, the installer saves them to
`userdata/<user>/config/steam-artwork-backup/<time>` in Steam's folder, and shows the
path. To go back, exit Steam and copy the files from there: `shortcuts.vdf` to
`config`, and the content of `grid` to `config/grid`. Later changes to the list of
apps are lost when you restore an older `shortcuts.vdf`.

To remove an app, use Steam: right-click it, then Manage > Remove non-Steam game.

## The project file

`prepare` writes `steam-artwork.json`, which you can also edit:

```json
{
  "name": "Spotify",
  "flatpak": "com.spotify.Client",
  "artwork": {
    "icon": "icon.png",
    "banner": "banner.png",
    "title": "title.png",
    "thumbnail": "thumbnail.png",
    "splash": "splash.png"
  }
}
```

For your own program, use these instead of `flatpak`:

```json
{
  "name": "My Game",
  "app_dir": "../dist/linux-amd64",
  "exe": "mygame",
  "install_dir": "~/Applications/my-game",
  "launch_options": "-fullscreen"
}
```

| Field            | Meaning                                                                         |
|------------------|---------------------------------------------------------------------------------|
| `flatpak`        | ID of a Flatpak                                                                 |
| `exe`            | program on the Deck, starting with `/` or `~/`; with `app_dir` relative to that |
| `app_dir`        | folder with the app, relative to the project file; all of it is packed          |
| `install_dir`    | where the app goes on the Deck, default `~/Applications/<name>`                 |
| `launch_options` | arguments for the program                                                       |
| `start_dir`      | working directory, default is the folder of the program                         |

An update replaces the files of the app and keeps all others in `install_dir`, such as
saved games.

## How it works

Steam has no official interface for this, so the tool writes Steam's own files in
`userdata/<user>/config`:

- `shortcuts.vdf` lists the non-Steam apps, in a binary format. The tool only writes it
  if it can reproduce the existing file exactly, so unknown content isn't lost.
- `grid` holds the artwork, named after the app's ID: `<id>_icon`, `<id>_hero` (banner),
  `<id>_logo` (title), `<id>p` (thumbnail) and `<id>` (splash).

The formats were checked against the sources of
[Steam ROM Manager](https://github.com/SteamGridDB/steam-rom-manager) and
[SteamTinkerLaunch](https://github.com/sonic2kk/steamtinkerlaunch).

## Rights

Artwork, names and logos belong to their owners. Check that you may pass them on
before you publish a package. This project isn't affiliated with Valve, Planet Suj or
SteamGridDB.

## License

[MIT](LICENSE)
