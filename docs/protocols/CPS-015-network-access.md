# CPS-015 network access preflight

This partial profile recovers SEC-008 and tenant isolation from
`domain.Actor.Can` and `service.open` at `07e89270a834386acccdd4c9766603370d94c1c0`.
It applies to authenticated people on the ordinary network command path.
The authentication adapter supplies trusted scopes, password reset state
and any network binding. Compare opaque network IDs exactly.

1. A pending forced password change blocks writes with `password-change-required`.
2. A missing requested scope returns `forbidden`. Read and write are independent.
3. A different network binding or missing membership returns `not-found`.
4. Otherwise proceed to the remaining checks. This result grants no role or command authority.

Cases use a live, unfrozen network, active members or an authenticated outsider,
current terms and valid requests. Read uses network lookup. Write uses a one-unit
trade proposal. System actors, exceptional recovery commands, lifecycle,
freeze, role, MFA and command checks remain outside the profile.
