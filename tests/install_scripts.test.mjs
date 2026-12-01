import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

// PowerShell is not available on Linux, so its installer cannot be exercised
// here. These assertions pin the two properties the relay depends on:
// git.gay is the distribution source and a SHA-256 check gates the install.
const ps = readFileSync(new URL('../scripts/install.ps1', import.meta.url), 'utf8');

test('PowerShell installer resolves releases from git.gay', () => {
  assert.match(ps, /https:\/\/git\.gay\/api\/v1\/repos\/starbyte\/xsh/);
  assert.match(ps, /https:\/\/git\.gay\/starbyte\/xsh\/releases\/download/);
  assert.doesNotMatch(ps, /raw\.githubusercontent\.com/);
});

test('PowerShell installer verifies SHA-256 before moving the binary', () => {
  const hashIndex = ps.indexOf('Get-FileHash');
  const moveIndex = ps.indexOf('Move-Item');
  assert.ok(hashIndex >= 0, 'Get-FileHash is missing');
  assert.ok(moveIndex >= 0, 'Move-Item is missing');
  assert.ok(hashIndex < moveIndex, 'hash verification must precede installation');
});
