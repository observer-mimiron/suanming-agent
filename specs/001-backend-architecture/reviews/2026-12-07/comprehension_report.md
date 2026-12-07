**What this proposes**

The plan reorganizes one Go backend into API, application, domain, and infrastructure responsibilities while preserving its external behavior and deployment relationships. A consultation coordinates routing, session state, planning, expert execution, and final delivery; domain modules provide discipline-specific rules and queries. Migration proceeds in five independently testable batches, with compatibility checks and rollback evidence.

**How the existing system works, per this document**

The backend currently uses Gin for HTTP/SSE and Eino for routing and expert graphs. The runtime has shared unexported methods across the executor, graph nodes, and question-splitting flow, while the state package combines asset rules with storage. The document says existing protocols, persistence shape, locking, budgets, and streaming boundaries must be preserved, but does not describe the current end-to-end flow in enough detail to paraphrase it separately from the proposed flow.

- **Major — Existing workflow, lines 15–18 and 84–92:** The execution chain is presented without distinguishing which steps describe current behavior and which are proposed responsibilities. A new reader cannot tell how the existing system reaches the same outcomes or where the migration changes control flow.
- **Major — Routing and admission, lines 35 and 87–91:** “Routing advisor” and “admission” are named, but their decisions and relationship to the local-fact route are not explained. In particular, the reader cannot tell when the advisor is invoked or what happens when admission rejects a request.
- **Major — Graph callbacks and state ownership, lines 81–82:** The graph returns control through preparation, dispatch, and collection callbacks, but the document does not explain who invokes them, what each returns, or which component owns and updates the shared session during the turn. This makes the proposed interaction between the three child packages difficult to reconstruct.
- **Nit — Project-specific concepts, lines 38–39, 50 and 91:** “Asset,” “问事,” and the distinction between primary and secondary expert roles are used as design boundaries without a brief definition. A reader unfamiliar with this application cannot reliably infer what is bound, reused, or dispatched.
