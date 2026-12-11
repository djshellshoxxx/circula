# Economic simulation and multi-objective optimization

Status: proposed engineering qualification extension; existing core specifications and release gates remain authoritative. Numerical thresholds are proposed and require calibration/approval.

## Mission and measurable objectives
Circula seeks broad, sustained voluntary participation, new active members, useful exchanges, equitable access and resilience. Poverty elimination is an aspiration, not a guaranteed outcome of mutual credit. Credits are network accounting units, not guaranteed purchasing power. Measure essential-needs access separately from credit balances; scarcity, external prices, labor capacity and distribution constrain outcomes.
## Model
Synthetic households/members have heterogeneous needs, productive capacity, inventory, time, credit limit, balance, trust, connectivity, adoption cost and participation propensity. Model essential goods/services, nonessential demand, matching friction, external supply shocks, seasonality, churn, newcomers, disability/access constraints, unequal starting resources and collusion. No sensitive real profiles by default. Events: join, offer, request, match, reserve, fulfill, settle, dispute, reward, exit, policy update. Model unmet demand explicitly; never treat a reward as physical supply.
## Metrics
Primary: unique active members per eligible population, newly activated members (first meaningful completed trade), 30/90-day retention. Secondary: fulfilled needs ratio, essential demand fulfilled, median member net benefit (declared utility minus time/cost in simulation), completed useful trades, credit velocity, distribution of access and concentration, dispute rate, reward cost and unmet essential needs. Report subgroup and worst-decile outcomes, not only averages. Define activation and active windows before experiment; exclude artificial/reversed activity. Poverty proxy = share of simulated households with unmet essential basket over defined period; explicitly not real poverty measurement.
## Optimization formulation
Maximize vector (active ratio, new activation, retention, essential fulfillment, median net benefit, worst-decile access); minimize (unmet needs, concentration, disputes, reward cost). Hard constraints: LED-1..7, authorized gross budget, member credit limits, privacy, no forced participation, bounded weights, no artificial activity rewards. Use Pareto frontier rather than a single arbitrary score. For ranking candidates use preapproved normalized weights and sensitivity analysis; never trade away hard constraints for participation.
## Parameter search
Vary each run using versioned configuration: base reward, category weights, MFA/key/FHE/ZK multipliers, referral milestone shares, budget, controller gain, deadband, smoothing, evaluation interval, caps and maturity windows. Proposed simulation ranges: gain 0–0.5, daily step 0–5%, weight 0.5–2x, smoothing 7–30 days, referral maturity 14–90 days, privacy multiplier 1–2x. Budget ranges expressed relative to authorized simulated trade volume; no production defaults implied. Use baseline no rewards, fixed rewards, adaptive controller, privacy-weighted, referral-weighted, essential-access-focused and mixed modes. Compare paired seeds. Start with space-filling Latin hypercube/random search; refine feasible Pareto candidates using constrained Bayesian optimization or evolutionary search only if justified. Keep held-out seeds and shock scenarios untouched until final evaluation.
```text
for config in candidate_generator(search_space, seed):
  results = simulate(config, training_scenarios, paired_seeds)
  if any hard_constraint_violation: reject(config)
  else: update_pareto_front(config, metrics, uncertainty)
freeze finalists
evaluate finalists on unseen seeds and stress scenarios
report frontier, confidence intervals, tradeoffs, worst cases
recommend shadow trial; never auto-activate production policy
```
```mermaid
flowchart TD
 A[Versioned scenarios and parameter ranges] --> B[Candidate generator]
 B --> C[Deterministic simulation]
 C --> D{Hard constraints pass?}
 D -->|No| E[Reject and retain evidence]
 D -->|Yes| F[Pareto ranking]
 F --> B
 F --> G[Frozen finalists]
 G --> H[Held-out validation]
 H --> I[Governance review and shadow trial]
```
## Experimental design
Population 100/1000/10000; horizon 30/90/365 days; at least 20 paired seeds for screening finalists, increase until uncertainty is useful. Proposed initial search 100 candidates on small scenarios, top feasible 10–20 on larger scenarios, then held-out validation. Budget compute and stop on diminishing improvement, not arbitrary endless search. Record config hash, code revision, seed, event counts, runtime, metric definitions, failures and uncertainty. Compare to static/no-reward baselines and report adverse results. Use bootstrap intervals across independent seeds; do not treat events from same run as independent samples.
## Example
Candidate A activates 70% but essential fulfillment 50%; B activates 65% and fulfills 80%. Neither automatically wins; governance reviews Pareto tradeoff and minimum access thresholds. A candidate with 90% activity but budget violation is rejected regardless of score.
## Simulation's own tests
Independent small reference ledger and hand-calculated fixtures; deterministic replay; zero-gain equals fixed baseline; no supply implies zero fulfillment; conservation after each event; metamorphic tests (renaming member IDs preserves symmetric results, scaling units preserves ratios when rounding permits); fuzz config and event sequences; stress large populations; validate optimizer on synthetic known-optimum functions and infeasible regions; detect train/holdout leakage; compare independent implementation of metrics; test missing observations, extreme parameters, seed variation and deliberately injected bugs. Verify parallel runs do not share mutable state. Test statistical reporting on known distributions and reproducibility across supported environments.
## Limits and do/don't
DO model scarcity, unequal access, external shocks, strategic behavior and uncertainty; publish assumptions and negative outcomes. DON'T equate credit issuance with wealth, trade count with welfare, simulation with causal proof, or optimize vulnerable groups away. No invasive telemetry, coercive incentives or automatic production policy deployment. Simulation cannot establish elimination of poverty or predict macroeconomic disruption. Real-world pilot requires consent, governance, privacy review and rollback criteria.
## Activation gate
Require feasible held-out performance, no invariant violation, documented fairness and access tradeoffs, independent model review, approved economic targets and budget, shadow mode and staged reversible pilot. Monitor actual outcomes with privacy-preserving aggregates; stop on budget breach, instability, deteriorating essential access or abuse. Recalibrate only under approved policy.
