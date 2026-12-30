# D07 · Research and creative workbench

29 December 2026 · [Phase brief](desk-phases/D07-Skills.md) · [Master plan](FRIDAY-Desk-Plan.md)

Local implementation and offline acceptance. No coordinator rollout or changes to desktop startup. The mechanical case is a built-in example. The public-source review API consumes supplied references. There is no autonomous web crawl.

## Run the model

Close an older panel first. From the repository root, run the following command in the signed-in GNOME session.

```sh
python3 clients/linux/scripts/panel_gtk4.py --studio
```

![Generated practice canvas showing a selected connecting rod in the inline slider-crank example](D07-studio.png)

The model starts without a camera. Use Pause or Space to freeze a cycle. Choose ¼ speed, toggle Cutaway, rotate with R, choose the highlighted part or select one of three shot positions. The assembly uses an orthographic view and simplified solid components. The link constraints are evaluated at the pin centres. Surface overlap near an edge-on view is approximate. This is a motion illustration, not a manufacturing drawing.

1. Connect the charger, open the lid and turn off Presentation. For hands, install the [local runtime](evidence-D04.md) if needed and press **Start tracking**. Confirm the physical webcam light when prompted before arming. Gesture tracking has no idle deadline.
2. Hold both index fingers up with other fingers curled. The selected hand gets a red dot and the other gets a mint dot. Press **G** once both dots appear.
3. Widen the gap to zoom in or narrow it to zoom out. Move both hands sideways together to rotate around the vertical axis. A held open palm pauses the model and disarms tracking. Use Play to restart playback and G to re-arm. Changing study, layout or focus can end tracking. No OS input is emitted.
4. Choose designs A, B and C. Each runs the same 361-angle fixture. Radius and rod length are illustrative inputs. For an inline slider at angle θ, pin position is (r cos θ, r sin θ) and slider position is r cos θ + √(L² − r² sin² θ). The two extreme positions differ by 2r. The calculated strokes are 48, 64 and 64 mm.
5. Scroll below the board. The evidence panel names each reference and gives the scope limitation. Select the energy claim to see an unverified result. This hides the model and withholds visual shots from the bundle. Geometry alone cannot establish net energy production.
6. **Open sketch camera** is a separate ten-second trial. It needs a focused unmirrored primary laptop Controls display, camera idle, tracking off and Desk Mode off. Check the light and choose **Capture one sketch**. The local still disappears after 15 seconds or when focus is lost. It is excluded from reports, shared canvases and disk. No sketch interpretation or remote rendering is performed.

The [City Tech experiment, p. 4](https://openlab.citytech.cuny.edu/grahman-eportfolio/files/2018/02/Slider-Crank-Mechanism.pdf#page=4) supports the stroke relationship. The [Johns Hopkins laboratory guide, p. 1](https://www.ce.jhu.edu/dalrymple/classes/202/Rigid-Body_Kinematics_Lab.pdf#page=1) describes the endpoint measurement. Neither supplies the illustrative design inputs.

## Export and inspect

The optional export environment needs python-docx, python-pptx, openpyxl, pycairo and pypdf. Use **Export six files** for a new user-local directory under `$XDG_STATE_HOME/friday-desk/studio` or `~/.local/state/friday-desk/studio`. The button shows the completed directory. The same data produces editable DOCX, PPTX and XLSX, a PDF, Markdown report and offline HTML preview. Each bundle is reopened and checked for the verdict, two source labels and three measurements before publication. Slides have editable text and static shot images.

```sh
lab=clients/linux/scripts/desk_research.py
bundle=$(python3 "$lab" export ./studio-output --revision B)
python3 "$lab" find "piston stroke" "$bundle/study.pdf"
python3 "$lab" export ./studio-output --unverified
```

Find ranks matching text lines in up to five selected PDFs, with page numbers and local links. Scans with no matching text remain unresolved. It does not infer OCR or synthesize an answer.

## Local review tools

- `python3 "$lab" replay incident.json` takes a JSON array of redacted entries such as `[{"second":0,"event":"timeout"},{"second":7,"event":"service_restart"}]`. Only relative seconds and the event codes sign_in_failed, sign_in_ok, service_restart, timeout, configuration_changed and recovery_ok are accepted. It returns a timeline, alternatives, missing evidence and recovery checks. Use only authorized or fictional events.
- `python3 "$lab" compare a.json b.json c.json` compares three supplied branch reports. Each contains the same 64-hex fixture_sha256 and a results object keyed by test name. Each test needs a boolean passed and nonnegative ms. The tool checks matching fixture revisions and test names, then ranks by correctness and p95. It does not check out or run repository code.
- `python3 "$lab" manifest ./skill-snapshot https://github.com/OWNER/REPO "$COMMIT" MIT /jobs/evidence` inventories a selected text-only snapshot with SKILL.md. Review the repository, full commit, license and file contents independently. The CLI computes local file hashes. It does not attest to remote provenance. Executables, links and bundled scripts are rejected. No external scripts are installed.

## Reviewed evidence operation

On a matching coordinator, use the existing admin authentication and the following API flow. The [HTTP lifecycle test](../internal/httpapi/evidence_test.go) provides a complete dummy example.

1. Submit the manifest to `POST /v1/tools/evidence`. A fixed built-in grouping operation runs a synthetic check. Review the returned inventory and approve its exact review_digest using `POST /v1/tools/{id}/approve`.
2. Send tool_id, approved_digest and directory to `POST /v1/recipes/evidence`. Review the resulting preview-only recipe using the normal review, dry-run and schedule endpoints.
3. Execute with grant_digest, target_output_dir and sources. Each source has a public HTTPS url, original URL in original, day in YYYY-MM-DD, position of support, counter or unknown, and optional watch. For an original set original equal to url. Remove personal information, secrets and URL parameters before use. Input validation cannot determine whether a page is public. There are no URL requests.
4. The result includes the chronological timeline, chains grouped by original, counterarguments and watchlist. Repetition does not verify a claim. The watchlist is returned for this review only. The coordinator stores approval and run records separately from the submitted rows. It does not add claims to memory.
5. Delete the tool with `DELETE /v1/tools/{id}`. Review, dry run, scheduling and execution recheck the live grant. To roll back, submit a previously reviewed snapshot as a new proposal and approve a fresh recipe. No previous execution grant is restored.

## Verification and remaining checks

- 101 Linux tests passed. Synthetic hand samples cover rotation, zoom and tracking loss. The model, private snapshot controls, export validation, missing PDF matches, branch comparison, manifest bounds and incident replay have offline coverage.
- Go packages passed with three network-listener tests excluded. The environment blocks binding test sockets for the Cognee client, relay and Groq fixtures. The D07 HTTP approval, grouping and revocation test runs in memory.
- Staged Linux install, module imports and uninstall tested with a placeholder CLI binary. The generated canvas and PDF were inspected. LibreOffice headless rendering did not complete here, so check final slide and document appearance on the target desktop.
- A real GNOME session, two physical hands and the webcam are still required for live acceptance. No remote render worker, scheduled source monitoring, unattended GitHub imports or live VPS deployment are enabled.
