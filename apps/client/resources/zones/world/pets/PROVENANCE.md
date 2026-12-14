# Aether pets

These models are not embedded in the client: they are NSGo resources the client downloads with the world zone after login (`apps/client/scene_loader.go`).

Six companions, the hunter panther and three summons are original designs built from the Kiln CAD sections in `assets_src/sanctuary.py`. Run `make build-sanctuary` to rebuild the static geometry, colour maps and metallic/roughness palettes; the generator writes the pet models into this directory. Models use metres with +Y up and +Z forward.
