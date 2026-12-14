# Aether Player Guide

[中文版](player-guide.zh-CN.md)

Aether is a cel-shaded action MMORPG: you fight in real time with a 6-slot skill bar, explore a 640 m × 640 m open world, and clear dungeons and raids with a Tank, a Healer and damage dealers. Everything the server decides (damage, cooldowns, loot, prices) is authoritative, so what you see in the panels is what the server holds.

## Controls

### Keyboard and mouse

- Move with `WASD` or the arrow keys; moving interrupts a cast in progress.
- Left click is the basic attack (the same 3-hit combo as `1`), left drag orbits and pitches the camera, and the mouse wheel zooms.
- Click a skill on the action bar to cast it; `Esc` closes the open panel or opens the menu.
- Each default key drives exactly one action. Everything except movement, targeting, jump, dash, chat and `Esc` can be rebound in the UI Add-ons panel, which also has a compact preset for small keyboards.

The 56 default key bindings, generated from the client's keymap:

<!-- generated:keys begin (internal/docscheck) -->
| Key | Action | Rebindable |
|---|---|---|
| `A` / `←` | Move left | no |
| `D` / `→` | Move right | no |
| `W` / `↑` | Move forward | no |
| `S` / `↓` | Move back | no |
| `Tab` | Cycle target | no |
| `F1` | Select party member 1 | no |
| `F2` | Select party member 2 | no |
| `F3` | Select party member 3 | no |
| `Space` | Jump / glide | no |
| `Shift` | Dodge-dash | no |
| `Enter` | Chat | no |
| `Esc` | Cancel / menu | no |
| `1` | Skill slot 1 (combo attack) | yes |
| `2` | Skill slot 2 (core skill) | yes |
| `3` | Skill slot 3 (shield / mitigation) | yes |
| `4` | Skill slot 4 (interrupt / control) | yes |
| `5` | Skill slot 5 (elemental skill) | yes |
| `6` | Skill slot 6 (burst) | yes |
| `Q` | Health potion | yes |
| `7` | Mana potion | yes |
| `R` | Restart the encounter | yes |
| `Z` | Summon / dismiss mount | yes |
| `E` | Interact / talk / gather | yes |
| `F` | Pick up loot | yes |
| `G` | Fly / land | yes |
| `X` | Descend while flying (hold) | yes |
| `` ` `` | Auto-run | yes |
| `/` | Walk / run | yes |
| `T` | Waypoint teleport | yes |
| `8` | Equip better gear | yes |
| `9` | Quick forge | yes |
| `H` | Hub / dungeon | yes |
| `J` | Next dungeon wing | yes |
| `.` | Set / clear focus target | yes |
| `C` | Character | yes |
| `B` | Bag & enhancement | yes |
| `V` | Skill book | yes |
| `N` | Talents | yes |
| `L` | Quest log | yes |
| `M` | World map | yes |
| `P` | Damage meter | yes |
| `,` | Combat log | yes |
| `O` | Friends | yes |
| `[` | Party | yes |
| `]` | Guild | yes |
| `Y` | Auction House | yes |
| `I` | Group Finder | yes |
| `U` | Shop | yes |
| `K` | Professions | yes |
| `F4` | Companions & summons | yes |
| `F5` | Achievements & titles | yes |
| `F6` | Events & season | yes |
| `F7` | UI add-ons & keybinds | yes |
| `F8` | Operations & safety | yes |
| `F9` | Hall of Glory (PvP, reputation, homestead, leaderboards, codex) | yes |
| `F10` | Help & guides | yes |
<!-- generated:keys end -->

Chat (`Enter`) understands slash commands such as `/roll`, `/roll <max>`, `/ready`, `/help` and `/friend add <name>`.

### Game controller

Standard layout (Xbox naming; PlayStation buttons map to the same positions):

| Control | Action |
|---|---|
| Left stick | Move |
| Right stick | Camera |
| `X` (Square) | Basic attack / skill 1 |
| `LB` `RB` `LT` `RT` | Skills 2–5 |
| Right-stick click | Skill 6 (burst) |
| `A` (Cross) | Jump / glide |
| `B` (Circle) | Dodge-dash |
| `Y` (Triangle) | Interact / talk / gather |
| D-pad | Potions, cycle target, pick up loot |
| `Start` | Command menu (every action without its own button) |
| `Back` | World map |

With a window open, the D-pad or left stick moves the highlighted control inside it, `A` presses it, `B` closes the window and `LB` / `RB` switch its tabs. While you play with a controller, every key hint shows your controller's buttons (Xbox, PlayStation, Nintendo or Steam Deck); the help panel (`F10`, or Help in the command menu) lists them next to the keyboard keys.

### Touch screens

On iOS, Android and mobile browsers a floating move stick appears under your left thumb; the right side holds attack, jump, dash, interact, skills 2–6, potion and target buttons. Drag one finger across the world to orbit the camera. The touch controls appear on your first touch and hide again as soon as you use a keyboard or controller.

## Classes and roles

Each class fills the 6-slot skill bar: slot 1 is a 3-hit combo, slots 2–4 are its core tools, slot 5 is an Elemental AoE skill and slot 6 is a 100-energy Elemental Burst. Hits fill the Elemental Energy gauge (`0..100`) shown on the action bar. The Skill Book (`V`) ranks each skill from `Lv.1` to `Lv.5` (`+12%` effectiveness per rank) for Gold and Aether Shards, and the talent tree (`N`) gives each class 6 talent nodes across 2 specialization branches, one point per level, with a free reset.

| Class | Role | Skills |
|---|---|---|
| Vanguard (`-class 0`) | Tank: holds threat, protects the party | `Shield Slam` (combo), `Taunt Roar`, `Aegis Ward` (mitigation), `Disrupt Bash` (interrupt), `Gale Shatter` (Gale AoE), `Celestial Bastion` (Ember burst + party ward) |
| Cleric (`-class 1`) | Healer: keeps the party alive, removes debuffs | `Radiant Bolt` (combo), `Holy Mend`, `Purify Pulse` (dispel), `Sanctuary`, `Radiant Bloom` (Frost AoE heal), `Astral Benediction` (Gale burst heal + cleanse) |
| Arcanist (`-class 2`) | Damage: burst and damage over time | `Arcane Bolt` (combo), `Solar Burn` (DoT), `Counterspell` (interrupt), `Starfall`, `Storm Nova` (Storm AoE), `Celestial Cataclysm` (Ember meteor burst, always crits) |

A party is three roles: the Tank pulls and taunts, the Healer heals and dispels, damage dealers kill and interrupt. When you play solo or a party is missing a role, AI companions fill the Tank, Healer or damage slot.

### Elements and reactions

Skills apply `Ember`, `Frost`, `Storm` or `Gale` auras. A second element on an aura triggers a reaction:

| Reaction | Elements | Effect |
|---|---|---|
| Steamburst | Ember + Frost | 80% of the triggering hit as bonus damage |
| Flashfire | Ember + Storm | 65% bonus damage and a Sunder Armor stack (+10% damage taken) |
| Brittlecharge | Frost + Storm | 45% bonus damage and Exposed (+30% damage taken for 5 s) |
| Galespread | Gale + any other aura | 50% bonus damage and a slow (Frostbite) |

Each reaction has a short internal cooldown per target, so alternate elements instead of spamming one pair.

### Movement

`Space` jumps; press it again in the air to open the glider, and ride the Gale updrafts to climb. `Shift` is a dodge-dash with invulnerability frames that costs stamina. Collect Skyseeds in the world to raise your maximum stamina permanently. Mounts (`Z`) run faster, and flying mounts take off with `G` (hold `X` to descend).

## The world

Sanctuary Town in the Windrise Plains is the safe hub: the forgemaster, quest keeper, merchant, dungeon guide, class trainer and the guard captain live there, and each of the other biomes (Dragonfrost Peaks, Amber Canyon, Emerald Wetlands) and the plains have an outpost quest giver. Across the continent you find 8 Aether Obelisks (teleport waypoints, `T`), 16 treasure chests, 12 Skyseeds, 6 Gale updrafts, 16 gathering nodes and 33 monster camps guarded by roaming packs and field elites, plus 2 World Bosses that the whole shard can fight together. The world map (`M`) supports pan, zoom, click-to-teleport and custom pins that also appear on the compass.

The Quest Log (`L`) tracks 58 quests: the main story, side chains (including a three-leg expedition across the peaks, canyon and wetlands), daily and weekly commissions and world bounties.

## Dungeons, raids and difficulties

Talk to the dungeon guide, use the Group Finder (`I`), or walk into a dungeon portal with your party; every run gets its own instance.

- Three 5-player dungeon wings: Aether Spire (Aether Sentinel), Frostspire Sanctum (Glacial Sovereign) and Astral Citadel (Astral Arbiter).
- The Abyssal Sanctum raid for 10 players with three bosses: Abyssal Warden, Frostfire Twins and Eclipse Emperor.

Every boss has a signature mechanic and a second phase. Bosses telegraph their attacks with ground markers: get out of red circles, stack inside gold circles, stand in the safe hole of a donut, and move away from the party when a marker follows you. Interrupt casts with `Disrupt Bash` or `Counterspell`, and kill orbs and adds before they detonate or overwhelm the healer.

There are 4 difficulty tiers:

| Difficulty | Boss health | Rewards |
|---|---|---|
| Normal | 1.0× | 1.0× |
| Heroic | 1.5× | 1.55× |
| Mythic | 2.2× | 2.25× |
| Mythic Ascent | 2.8× and more per keystone level | 3.1× plus keystone bonuses |

Raid bosses lock out weekly per difficulty; the week resets on Wednesday at 04:00 UTC.

### Mythic Ascent keystones

Mythic Ascent runs need a keystone, which opens one 5-player wing at a level from +2 to +15. Finishing within the timer upgrades the keystone: +3 levels within 60% of the timer, +2 within 80%, +1 in time; an over-time run does not upgrade it and pays half the keystone bonus. Every level above +2 adds bonus Gold and Aether Shards.

Weekly affixes rotate on the same reset. A keystone at +2 or higher has the week's first affix, +5 adds the second and +9 the third:

- **Frenzied**: the boss's final phase deals 30% more damage.
- **Volatile**: unstable orbs spawn from phase 2 and detonate on the party unless killed.
- **Hardened**: adds and crystals have 35% more health and the boss casts faster.
- **Tempest**: a storm gust periodically hits every player for a share of their maximum health.

## Professions

The Professions panel (`K`) has eight professions, each levelled from 1 to 100:

- Gathering: Mining, Herbalism and Fishing harvest the gathering nodes in the world (`E`). Nodes respawn on a timer, and you may refresh all of them once per UTC day.
- Crafting: Alchemy (potions and flasks), Blacksmithing (weapons and armor), Engineering (bombs and devices), Cooking (food buffs) and Arcane Crafting.

Crafting uses materials from your bag and your reagent bank. Each profession has two specializations with their own perks (more yield, cheaper crafts, stronger output), crafts can critically succeed for extra output, and crafting professions above level 1 grant small permanent combat bonuses. A Profession Master trains any profession for 40 Gold (+100 skill XP).

## Social systems

- **Party (`[`)**: up to 5 players; ready checks (`/ready`) and loot rolls (`/roll`). Raids take 10.
- **Group Finder (`I`)**: queue as Tank, Healer or damage for a dungeon, raid or PvP match across every room on the server.
- **Friends (`O`)**: friend requests, online presence, whispers, gifts and a block list.
- **Guild (`]`)**: found one for 100 Gold, up to 40 members with ranks and permissions, a message of the day, guild chat, a shared guild bank (32 slots with a log), donations, perks and a guild shop.
- **Mail**: send letters and items to any character, online or offline, for 5 Gold postage. Items that do not fit in your bag arrive by mail.
- **Hall of Glory (`F9`)**: PvP, reputation, your homestead, leaderboards and the codex.
- **Achievements and titles (`F5`)** and **events and the season (`F6`)**.

Report abusive players in the Operations & safety panel (`F8`); moderators act on reports, and chat passes through a word filter.

## Economy

- **Gold** comes from quests, monsters, bosses, selling to the merchant and the Auction House. It pays for skill ranks, enhancement, training, postage and guilds.
- **Aether Shards** drop from bosses and keystone runs and pay for enhancement and skill ranks.
- **Equipment**: 18 equipment slots and a 48-slot bag, plus a 48-slot bank. Enhance an equipment slot from `+0` to `+10` at the forgemaster (`B`); `8` equips better gear automatically, and `9` forges the best recipe you can afford.
- **Merchant**: Merchant Liora in Sanctuary Town sells potions and gear for Gold and buys back what you sold.
- **Auction House (`Y`)**: list items for other players. Listed items are held in escrow until they sell or expire and return by mail; a 5% fee is taken from each sale.
- **Starlight Wish (Shop, `U`)**: a wish banner paid with Starlight Crystals, which are earned only through play (check-ins, the season pass, world events, achievements and gift codes); there is no paid currency, and the shop shows the exact published rates, including the guaranteed reward on the 90th pull since the last top reward.

Boss loot uses pity protection: the longer you go without a rare drop from a table, the better your next chance.
