# FRIDAY • Flat Lab

**Ajay aur gang ke liye 36 extra features** · 28 December 2026 · Concept plan

Imagine raat ke 1:40 hain. Kitchen se tum bolte ho “Friday, render kitna bacha?” Kitchen ka speaker bolta hai “Estimate 11 minute. Ek frame mein machine ka gear ulta ghoom raha hai. TV pe dikhaun?” Tum bolte ho “Haan, aur pehle wala version side mein rakh.” Hall mein screen do parts mein split hoti hai. Desk ki red light batati hai ki control abhi bhi tumhare paas hai. Tum hawa mein ungli se frame select karte ho. FRIDAY ek chhota test render banati hai. Original safe hai.

Yeh proposed demo hai. Iske liye render progress, gear direction ka defined check, do paired rooms aur display chahiye. Pehla version ek laptop aur phone par simulate kar sakte hain.

## 01–08 • Flat mein FRIDAY ki presence

| # | Tum kya bologe | Flat mein kya hoga |
|---|---|---|
| 01 | “Friday, wake up.” | Ek red dot laptop ke corner se niklega, desk strip par travel karega aur TV par tumhare last project ka 3D view khulega. Shared display par private details hidden rahengi. |
| 02 | “Yahin batao.” | Nearest active mic answer ki jagah decide karega. Ek wake event par ek hi speaker bolega. Duplicate audio test pehle din se. |
| 03 | “Kitchen mein continue.” | Voice reply next sentence se kitchen mein resume hoga. Automatic handoff optional hai. Do log move karein toh FRIDAY guess nahi karegi. |
| 04 | “Sab so rahe hain.” | Audio earphones ya phone text par shift. Lamp dim. Sirf selected alerts. Subah previous settings restore. |
| 05 | “Room dikhao.” | Actual flat ke measurements se 3D model. Har paired device par current state aur last update. Lamp tap karke control karo. Offline device grey dikhega. |
| 06 | “Isko naam do Workshop.” | Lights, display layout, project tabs aur speaker volume ek scene mein save. “Wapas” sirf wahi settings restore karega jo tab se manually nahi badli. |
| 07 | “Guest mode.” | TV par shared controls aur game QR. Personal chats, calls, research aur account details private screen par rahenge. Guest access expire hoga. |
| 08 | “Friday, offline chal.” | Internet gaya toh local wake, Stop, timers, saved scenes aur simple room controls. Cloud research queue mein. Reconnect par stale physical actions replay nahi honge. |

**Signature look** — Dark screen par ek chhota red point. Listening mein ek arc, working mein progress ring, question par amber pulse. Mic off par explicit crossed-mic icon. No flashing effects. Screen aur light dono par ek hi state. A visible physical mute is part of the room setup.

## 09–16 • Screen ke bahar computer control

| # | Feature | Demo |
|---|---|---|
| 09 | Throw to TV | Laptop par selected 3D object ko phone swipe se TV par bhejo. Pura desktop mirror karne ki zaroorat nahi. Screen par object ki approved copy aayegi. |
| 10 | Air controls | Gesture mode on karke open palm se pause, pinch se zoom, haath ghumakar model rotate. Low confidence par ignore. Camera processing local aur visible. |
| 11 | Workbench | Phone ko top-down camera banao. Screw, gear ya circuit board ke chosen part ko point karo. FRIDAY label karegi, relevant manual kholegi aur uncertain match ko clearly mark karegi. |
| 12 | Wall blueprint | Projector available ho toh wall par exploded 3D view. “Motor hatao, sirf gears dikhao.” Model layers alag honi chahiye. Yeh projection hai, physical hologram nahi. |
| 13 | Pocket control deck | Old phone par current task ke hisaab se custom buttons. Render mein scrub, compare, export. Coding mein tests, diff, preview. |
| 14 | Physical shortcuts | NFC sticker on desk opens a workspace. Another tag loads an Axe Animation storyboard. Tags select scenes only. Sensitive actions need a paired device. |
| 15 | Progress in the room | Render 63% complete toh desk strip 63% fill. Git build fails toh ek short amber cue. “Kya hua?” par exact failing step. |
| 16 | Rewind | “Jo maine abhi change kiya tha usse pehle wala dikhao.” FRIDAY project snapshots, diffs aur preview compare karegi. Sirf saved states restore honge. |

## 17–24 • Research, public OSINT, coding aur cyber defence

**17. Evidence wall.** “Nadi ke andar bridge foundation kaise banate hain?” FRIDAY topic ko methods, engineering constraints, real examples aur exceptions mein divide karegi. Wall par claim select karne se original source, diagram reference, date aur uncertainty dikhegi. Three websites copying the same report count as one source family.

**18. Reverse research.** “Mere idea ko galat prove karne ki koshish karo.” Ek pass supporting evidence collect karega. Doosra strongest counterexamples aur missing assumptions dhoondhega. Phir FRIDAY batayegi ki kaunsa experiment decision change kar sakta hai.

**19. Viral clip detective.** Public clip ke keyframes, earliest located appearance, public archives, caption changes aur official statements ka timeline. Original upload unverified ho toh earliest found ko original declare nahi karna. Focus public claims, events and organizations. No personal dossiers.

**20. Research that comes back.** Ek question ko watchlist mein pin karo. Har scheduled refresh par FRIDAY sirf new evidence, corrected statements ya retractions dikhayegi. “Pichli baar ka conclusion ab bhi valid hai?” ka direct answer milega.

**21. Cyber replay.** Apne VPS aur apps ke authorized, redacted logs ko timeline mein replay karo. FRIDAY deployment, errors, login alerts aur service health correlate karegi. Har suspected cause ke saath evidence aur competing explanation dikhegi. Missing logs ko gap ki tarah mark karo.

**22. Blue-team challenge.** Friends ko fictional incident ke synthetic logs milenge. Ek team incident timeline banayegi, doosri false alarms identify karegi. Scoring evidence, containment choices and recovery par. Real services aur accounts game se bahar.

**23. Skill inspection bench.** GitHub se aayi skill ke declared permissions aur isolated test behaviour compare karo. Unexpected network request, secret access ya extra file writes par reject. Show the version diff before upgrading. A test pass is one signal, never a safety guarantee.

**24. Three prototypes, one winner.** “BeUnwrapd ka checkout teen tarah se dikhao.” Independent branches par prototypes, same fixtures, accessibility checks, mobile screenshots aur load measurements. Gang anonymously vote karegi. Winner ka diff review ke liye ready. No production deploy.

## 25–30 • Creation studio

**25. Sketch to prototype.** Notebook par UI draw karo, phone se capture karo, annotated layout approve karo, phir editable React preview ko TV par chalao. Phone se adjust spacing and color live.

**26. Machine explainer.** “Silai machine ka stitch slow motion mein dikhao.” Verified mechanical references se needle, hook aur thread ke linked motion ka 3D model. Pause, cutaway, rotate. Pehle ek accurate cycle verify karo, phir reel render.

**27. Axe Animation director.** Research → misconception → 30-second Hinglish script → shot list → Blender scene → private vertical preview. “Second shot mein camera andar le jao” par sirf affected shot re-render. Approved visuals and audio only.

**28. One project, six outputs.** Same source data se technical report, editable DOCX, PDF, PPTX, XLSX tracker aur one-page website. Numbers aur citations ek common source se. Export ke baad reopen, render aur cross-check. Missing details blank ya marked pending.

**29. Talk to your documents.** Do manuals, ek PDF aur apne notes select karo. “Dono ka claim alag kyun hai?” par exact pages side by side. OCR confidence low ho toh original crop dikhao. Handwriting guess ko fact mat banao.

**30. Borrow the gang's spare compute.** Jo dost volunteer kare uske plugged-in laptop ko selected non-sensitive animation frames ya test jobs milenge. Per-device CPU, RAM, time limit aur Stop. One frame test first. Laptop disconnect par unfinished frames reassign. No shared shell or private project folders.

## 31–36 • Jab poori gang flat par ho

| # | Mode | Flat experience |
|---|---|---|
| 31 | Escape room | TV par fictional mystery. Har phone par different clue. Correct answer par desk light next direction indicate karegi. Physical exits hamesha free. |
| 32 | Flat lore | Opt-in funny quotes, photos chosen by friends aur project milestones ka interactive timeline. “Ye dialogue kis night ka tha?” Source dikhega. No ambient recording. |
| 33 | Build roulette | Random prompt, 45-minute timer, teams ko equal constraints. Last 5 minutes par demos TV par auto-lineup. Anonymous voting. |
| 34 | Cinema | Supported local video par ambient lights scene colors follow karein. Pause par soft lighting, end par previous scene restore. Private messages screen par kabhi nahi. |
| 35 | Catch me up | Late aane wala dost QR join kare. Shared notes se 30-second recap, current build aur open question mile. Private conversations excluded. |
| 36 | The floor is a controller | Projector ya TV par original multiplayer puzzle. Phones motion controllers banenge. Sabko alag dial milega. Milkar virtual machine ko correct speed par synchronize karo. |

## FRIDAY ko skills kaise yaad rahengi?

| Layer | Kya store hoga | Example |
|---|---|---|
| Skill catalogue | Name, description, version, repository, license, supported inputs, permissions, test status | “Generate technical slides” |
| Tools | Actual allowed operations with input and output schemas | Read approved files, create PPTX, render preview |
| Memory | User preferences, past result quality, corrected mistakes, project facts | “Ajay wants Hinglish narration and a diagram before theory” |
| Task state | Current step, selected skill versions, proof and next action | “Source checked, 3D motion awaiting review” |

**Example** — “Friday, ye viral machine real hai? Agar haan toh working animation banao.” Load the claim-checking skill first. If evidence is weak, return an uncertainty card. If supported, load the mechanical modelling and storyboard skills. Render a short preview. Memory stores the preferred visual style and verified references. A downloaded instruction never becomes a permanent user rule.

Use the current [tool registry](../internal/tools/registry.go) for publisher/version records, review, approval and revoke. Extend [recipe compilation](../internal/recipes/compile.go) for reusable workflows and the existing Axe preview concept. Neither module alone implements the proposed skill importer. Pin a commit, review bundled files and licenses, test with dummy data and no credentials, grant the minimum necessary tools, keep rollback, and recheck updates. Load skill descriptions first, then only the relevant instructions. No automatic execution of repository scripts.

## GitHub shortlist

These are candidates for evaluation. They are not downloaded, installed or certified for FRIDAY.

| Project or reference | Use in the flat |
|---|---|
| [Home Assistant](https://github.com/home-assistant/core) · [ESPHome](https://github.com/esphome/esphome) | Local room state, approved device actions and sensor events |
| [Linux Voice Assistant](https://github.com/OHF-Voice/linux-voice-assistant) · [Assist satellites](https://www.home-assistant.io/actions/assist_satellite.ask_question/) | Voice endpoint experiments, room questions and follow-ups |
| [WLED](https://github.com/wled/WLED) · [Hyperion](https://github.com/hyperion-project/hyperion.ng) · [Snapcast](https://github.com/snapcast/snapcast) | Light effects, compatible ambient video and synchronized audio. Speaker handoff logic belongs in FRIDAY. |
| [MediaPipe](https://github.com/google-ai-edge/mediapipe) · [Gesture guide](https://ai.google.dev/edge/mediapipe/solutions/vision/gesture_recognizer/web_js) | Hand tracking and gesture prototypes |
| [Agent Skills](https://github.com/agentskills/agentskills) · [OpenAI Plugins](https://github.com/openai/plugins) | Format and integration examples. Adapt platform-specific tools individually. |
| [Open Deep Research](https://github.com/langchain-ai/open_deep_research) · [Literature review](https://github.com/K-Dense-AI/scientific-agent-skills/tree/main/skills/literature-review) | Research planning and citation review patterns |
| [Bellingcat Toolkit](https://github.com/bellingcat/toolkit) | Public media verification methods and archives. Review tool terms individually. |
| [Sigma](https://github.com/SigmaHQ/sigma) · [OpenSSF Scorecard](https://github.com/ossf/scorecard) | Defensive detection rules and supply-chain review signals |
| [Vercel Agent Skills](https://github.com/vercel-labs/agent-skills) | React performance review for your own projects |
| [docx](https://github.com/dolanmiu/docx) · [PptxGenJS](https://github.com/gitbrent/PptxGenJS) | Build original editable document and presentation skills. Review each third-party license before use. |
| [OWASP agent security guidance](https://cheatsheetseries.owasp.org/cheatsheets/AI_Agent_Security_Cheat_Sheet.html) | Permission boundaries, untrusted content and skill review |

## Build the illusion in four demos

1. **Laptop + phone now.** Use the Linux laptop as the screen and a paired phone as the control deck. Show the red point, an evidence wall, a live progress ring and a rotating sample mechanism. Test with a public claim whose answer is uncertain. Zero new hardware required for the simulated room.
2. **One physical corner.** Add a compatible desk light and voice endpoint. One response per wake. Local Stop. One NFC scene. Validate manual overrides and what happens when the network drops.
3. **Two rooms.** Pair a second speaker and mic. Move a conversation between rooms, test simultaneous requests from friends and protect private replies. Add the 3D flat view after measuring room dimensions.
4. **The gang demo.** Run the mystery game, throw a model to TV, compare prototypes and turn the winning idea into a short private preview. One command restores the room. Repeat with a disconnected device and verify graceful fallback.

**For the 8 GB laptop** — Start with one heavy job at a time. Keep room events and mute controls local. Use the VPS for queued research and task state. For always-on local control when the laptop sleeps, plan a separate low-power hub. A supported display, projectors, sensors, lights and extra voice endpoints are optional additions. Check existing hardware before buying anything.
