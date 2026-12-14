# Aether painted icons

These 113 JPEGs are the painted item, gear and skill icons and the empty equipment slot pictures, part of the illustration set described in `THIRD_PARTY_NOTICES.md` ("Illustration and interface artwork"). They are not embedded in the client: they download with the world zone after the login screen appears (`apps/client/scene_loader.go`). Until they arrive, or if the download fails, the UI shows the icons drawn in Go for the same item, skill emblem or slot (`apps/client/art_assets.go`, `apps/client/icons_gen.go`, `apps/client/gear_icons.go`).

`apps/client/icon_art.go` maps items to their files, `skill_c<class>_<slot>.jpg` are the class skill emblems, and the `gear_*.jpg` and `icon_weapon.jpg` files double as the empty paperdoll slot pictures.
