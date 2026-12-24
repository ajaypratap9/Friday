# ADR 0001: Personal-Environment-Only Scope

- **Date:** 2026-12-24
- **Status:** Accepted (Owner Requirement)
- **Context:** The `FRIDAY-Build-Plan` includes readiness items that reference commercial/distribution considerations (e.g., Play Store policy notes, commercial weight licenses, public release packaging). On 2026-12-24, the owner clarified: FRIDAY is strictly for his personal environment and will not be launched or distributed publicly.
- **Decision:** Follow `instructions.md` ("Owner requirements override examples"):
  1. Optimize architecture, setup, and packaging for single-owner personal Linux + Android usage rather than public/multi-user distribution.
  2. Retain all safety, privacy, revocation, rollback, verification-receipt, and provider-boundary rules from the PRD because they protect the owner's personal devices and accounts.
  3. Treat public distribution items (e.g., Play Store full-screen policy review or public redistributable ISO publishing) as out-of-scope unless the owner explicitly requests them later.
- **Consequences:** Simpler personal deployment and sideloaded/personal Android builds while keeping strict security and verification gates intact.
