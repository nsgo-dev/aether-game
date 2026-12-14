package main

// itemIconFiles maps items to their painted illustration, a world-zone file under icons/ (resources/zones/world/icons/). itemIconSource falls back to the icon drawn in Go until it downloads.
var itemIconFiles = map[string]string{
	// Consumables & Currency
	"health-potion":     "icon_potion_hp.jpg",
	"mana-potion":       "icon_potion_mp.jpg",
	"iron-ore":          "iron-ore.jpg",
	"sunleaf-herb":      "sunleaf-herb.jpg",
	"frost-fish":        "frost-fish.jpg",
	"wild-meat":         "wild-meat.jpg",
	"arcane-gear":       "arcane-gear.jpg",
	"starlight-essence": "starlight-essence.jpg",
	"cooked-frostfish":  "cooked-frostfish.jpg",
	"cooked-roast":      "cooked-roast.jpg",
	"cooked-skewers":    "cooked-skewers.jpg",
	"feast-starlight":   "feast-starlight.jpg",
	"feast-royal":       "feast-royal.jpg",
	"flask-arcane":      "flask-arcane.jpg",
	"whetstone-star":    "whetstone-star.jpg",
	"arcane-bomb":       "arcane-bomb.jpg",
	"rocket-boots":      "rocket-boots.jpg",
	"scroll-haste":      "scroll-haste.jpg",
	"crystal-hearth":    "crystal-hearth.jpg",
	"elixir-fury":       "elixir-fury.jpg",
	"elixir-aegis":      "elixir-aegis.jpg",
	"potion-purify":     "potion-purify.jpg",
	"gem-ruby":          "gem-ruby.jpg",
	"gem-sapphire":      "gem-sapphire.jpg",
	"gem-emerald":       "gem-emerald.jpg",
	"gem-topaz":         "gem-topaz.jpg",
	"gem-amethyst":      "gem-amethyst.jpg",
	"gem-diamond":       "gem-diamond.jpg",
	"aether-shard":      "icon_shard.jpg",

	// Weapons (10 unique)
	"starter-blade":       "item_starter_blade.jpg",
	"zenith-blade":        "item_zenith_blade.jpg",
	"celestial-staff":     "item_celestial_staff.jpg",
	"glacier-blade":       "item_glacier_blade.jpg",
	"aether-relic-blade":  "item_aether_relic_blade.jpg",
	"astral-greatsword":   "item_astral_greatsword.jpg",
	"starlight-wand":      "item_starlight_wand.jpg",
	"windcleaver-axe":     "item_windcleaver_axe.jpg",
	"silverwing-crossbow": "item_silverwing_crossbow.jpg",
	"gleam-handbow":       "item_gleam_handbow.jpg",

	// Chest Armor & Robes (9 unique)
	"starter-cuirass":       "item_starter_cuirass.jpg",
	"knight-cuirass":        "item_knight_cuirass.jpg",
	"starweave-robe":        "item_starweave_robe.jpg",
	"aether-aegis-plate":    "item_aether_aegis_plate.jpg",
	"astral-plate":          "item_astral_plate.jpg",
	"sakura-kimono":         "item_sakura_kimono.jpg",
	"academy-sailor-dress":  "item_academy_sailor_dress.jpg",
	"rose-witch-gown":       "item_rose_witch_gown.jpg",
	"azure-academy-uniform": "item_azure_academy_uniform.jpg",

	// Cloaks & Backpieces (5 unique)
	"windwing-cloak":    "gear_cloak.jpg",
	"frostweave-mantle": "item_frostweave_mantle.jpg",
	"seraphim-mantle":   "item_seraphim_mantle.jpg",
	"seraph-wings":      "item_seraph_wings.jpg",
	"ribbon-cape":       "item_ribbon_cape.jpg",

	// Head Accessories (6 unique)
	"starlight-helm":    "gear_helm.jpg",
	"crown-of-eternity": "item_crown_of_eternity.jpg",
	"valkyrie-diadem":   "item_valkyrie_diadem.jpg",
	"astral-crown":      "item_astral_crown.jpg",
	"sakura-bow":        "item_sakura_bow.jpg",
	"cat-ear-band":      "item_cat_ear_band.jpg",

	// Neck (2 unique)
	"crescent-pendant": "gear_neck.jpg",
	"zephyr-amulet":    "item_zephyr_amulet.jpg",

	// Shoulders (2 unique)
	"lionheart-pauldrons": "gear_shoulder.jpg",
	"frostfang-pauldrons": "item_frostfang_pauldrons.jpg",

	// Shirt & Tabard (2 unique)
	"moonsilk-shirt":      "gear_shirt.jpg",
	"aether-order-tabard": "gear_tabard.jpg",

	// Wrists (2 unique)
	"mithril-bracers": "gear_wrist.jpg",
	"runic-vambraces": "item_runic_vambraces.jpg",

	// Hands (2 unique)
	"dragonscale-gauntlets": "gear_hands.jpg",
	"starforged-gauntlets":  "item_starforged_gauntlets.jpg",

	// Waist (2 unique)
	"obsidian-belt":    "gear_waist.jpg",
	"celestial-girdle": "item_celestial_girdle.jpg",

	// Legs (3 unique)
	"sanctum-greaves": "gear_legs.jpg",
	"glacial-cuisses": "item_glacial_cuisses.jpg",
	"astral-greaves":  "item_astral_greaves.jpg",

	// Feet (2 unique)
	"silverwing-boots":  "gear_feet.jpg",
	"windstrider-boots": "item_windstrider_boots.jpg",

	// Rings (5 unique)
	"crimson-signet":  "gear_ring1.jpg",
	"amethyst-band":   "gear_ring2.jpg",
	"windsong-signet": "item_windsong_signet.jpg",
	"sunfire-band":    "item_sunfire_band.jpg",
	"lunaria-signet":  "item_lunaria_signet.jpg",

	// Trinkets (5 unique)
	"starter-charm":       "gear_trinket1.jpg",
	"phoenix-ember-charm": "gear_trinket2.jpg",
	"dawn-emblem":         "item_dawn_emblem.jpg",
	"sovereign-sigil":     "item_sovereign_sigil.jpg",
	"starlight-chalice":   "item_starlight_chalice.jpg",

	// Offhands (7 unique)
	"astral-aegis-shield": "gear_offhand.jpg",
	"radiant-aegis":       "item_radiant_aegis.jpg",
	"aether-grimoire":     "item_aether_grimoire.jpg",
	"windwood-buckler":    "item_windwood_buckler.jpg",
	"thorned-bulwark":     "item_thorned_bulwark.jpg",
	"celestial-codex":     "item_celestial_codex.jpg",
	"royal-tower-shield":  "item_royal_tower_shield.jpg",
}
