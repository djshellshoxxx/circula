'use strict';

// Explicit bounded allowlist. Do not import the broad source pages.js.
const n = (st) => `/n/${st.slug}`;
const PAGES = [
  ['login', null, () => '/login', 'login'],
  ['register', null, () => '/register', 'register'],
  ['password change', 'alice', () => '/account/password', 'password'],
  ['active sessions', 'alice', () => '/account/sessions', 'sessions'],
  ['time zone', 'alice', () => '/account/time-zone', 'time_zone'],
  ['network home (Alice)', 'alice', n, 'dashboard'],
  ['network home (admin)', 'admin', n, 'dashboard'],
];
module.exports = { PAGES, n };
