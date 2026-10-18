# Contributors

DIASIM is the work of the people below. Each entry says what they
contributed; the history of the repository has the details.

When you contribute, add yourself here in the same pull request (see
[CONTRIBUTING.md](CONTRIBUTING.md)).

## Maintainer

- **Letterio Galletta** — maintainer. Redesign of the core: the API for
  algorithms, determinism and the canonical order of events, the semantics
  of crashes and restarts, outputs and marks, the structured trace, the
  record of decisions and replay, random streams, the adversary API and its
  strategies, failure models. Campaigns, statistics and measures
  (`pkg/experiment`, `pkg/stats`, `pkg/metrics`), `pydiasim`. Audit and
  rewrite of the examples, documentation and tutorial.

## Original prototype

- **Irene Scarpanti** — original prototype (February–September 2026): the
  compute–commit simulation engine, injection of crash, link and Byzantine
  failures, the first versions of the flooding, Bully, Raft (with a robust
  variant against forged terms) and Bracha examples, the robustness and
  scalability benchmarks, and a parallel engine based on CMB
  synchronization. The prototype is described in her
  master's thesis, *A Deterministic Simulator for Evaluating the Correctness
  and Robustness of Distributed Algorithms* (Master's Degree in "Software:
  Science and Technology", University of Florence and IMT School for Advanced
  Studies Lucca, academic year 2025–2026).
