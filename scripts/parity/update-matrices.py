#!/usr/bin/env python3
"""Refresh parity/protocol-candidates.csv and parity/feature-matrix.csv from
the implementation evidence (TC-31-008/009/010).

* protocol-candidates.csv: one row per registered adapter (protocols/all/all.go)
  under its planning work package (PR-001..PR-040); status FIXTURE-PARITY when
  protocols/<id>/PARITY.md exists; firmware column states that no physical
  device has been verified (never claimed without evidence). Planned packages
  without an adapter stay listed as NOT-IMPLEMENTED.
* feature-matrix.csv: status from docs/traceability.csv — IMPLEMENTED-TESTED
  when every evidence item is concrete, PENDING-EVIDENCE otherwise; the
  test_evidence column carries the traceability evidence.
"""
import csv, os, re, sys

app = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
def read(p):
    with open(p, encoding='utf-8-sig', newline='') as f:
        return list(csv.DictReader(f))

def write(p, rows, cols):
    with open(p, 'w', encoding='utf-8', newline='') as f:
        w = csv.DictWriter(f, fieldnames=cols)
        w.writeheader()
        w.writerows(rows)

ports = {}
for r in read(os.path.join(app, 'parity/upstream/ports.csv')):
    ports[r['class'].lower()] = r['port']
allgo = open(os.path.join(app, 'protocols/all/all.go'), encoding='utf-8').read()

# ---------------------------------------------------------------- protocols
# One row per registered adapter (protocols/all/all.go, `<pkg>.New(), // PR-NNN`),
# keyed by the planning work package (PR-001..PR-040 in the planning package's
# parity/protocol-candidates.csv). A package whose planning name differs from
# the upstream protocol id keeps that name in `planned_as` (PR-007 "queclink"
# is upstream's `gl200`); an adapter implemented in addition to a package's
# planned protocol is marked scope=additional (PR-015 also ships `naviset`, a
# separate upstream protocol next to `navis`). A planned package without a
# registered adapter stays visible as NOT-IMPLEMENTED.
alias = {'queclink': 'gl200'}
cols = ['id', 'protocol', 'planned_as', 'scope', 'baseline', 'status', 'port', 'firmware', 'evidence', 'note']

own = os.path.join(app, 'parity/protocol-candidates.csv')
spec = os.path.join(os.path.dirname(os.path.dirname(app)), 'trackcore', 'parity', 'protocol-candidates.csv')
planned = {}  # PR id -> planning protocol name
if os.path.exists(spec):
    for r in read(spec):
        planned[r['id']] = r['protocol']
else:  # planning package not checked out next to the app: keep what we have
    for r in read(own):
        if r.get('scope', 'planned') == 'planned':
            planned[r['id']] = r.get('planned_as') or r['protocol']

registered = re.findall(r'^\s*(\w+)\.New\(\),\s*//\s*(PR-\d{3})\b', allgo, re.M)
if len({p for p, _ in registered}) != len(registered):
    sys.exit('duplicate adapter registration in protocols/all/all.go')
by_pkg = {}
for pid, pkg in registered:
    if pkg not in planned:
        sys.exit(f'{pid}: unknown work package {pkg}')
    by_pkg.setdefault(pkg, []).append(pid)

rows = []
for pkg in sorted(planned):
    name = planned[pkg]
    want = alias.get(name, name)
    pids = by_pkg.get(pkg, [])
    if want not in pids:
        rows.append({'id': pkg, 'protocol': want, 'planned_as': name, 'scope': 'planned',
                     'baseline': 'Traccar v6.17.0 @45ae7321 (pinned)', 'status': 'NOT-IMPLEMENTED',
                     'port': ports.get(want, ''), 'firmware': '', 'evidence': '', 'note': ''})
    for pid in sorted(pids, key=lambda p: (p != want, p)):
        parity = os.path.join(app, 'protocols', pid, 'PARITY.md')
        ok = os.path.exists(parity)
        note = ''
        if pid != want:
            note = f'additional adapter delivered with {pkg} ({want}); separate upstream protocol, not a planning candidate'
        elif name != pid:
            note = f'planning name "{name}"; upstream protocol id is {pid}'
        rows.append({
            'id': pkg, 'protocol': pid, 'planned_as': name if pid == want else '',
            'scope': 'planned' if pid == want else 'additional',
            'baseline': 'Traccar v6.17.0 @45ae7321 (pinned)',
            'status': 'FIXTURE-PARITY' if ok else 'NOT-IMPLEMENTED',
            'port': ports.get(pid, ''),
            'firmware': 'NOT VERIFIED ON PHYSICAL DEVICE' if ok else '',
            'evidence': f'protocols/{pid}/PARITY.md; tests/fixtures/protocols/{pid}/' if ok else '',
            'note': note,
        })
write(own, rows, cols)

# Evidence exists but the acceptance target is not (fully) met: never hide it.
overrides = {
    'TC-31-004': 'PARTIAL: 100/1k/5k meet P95<1s; 10k not met on lab host (tests/load/RESULTS.md)',
    'TC-31-005': 'PARTIAL: reconnect storms pass; 30-min soak only, 72h soak not performed',
}
trace = {r['id']: r['evidence'] for r in read(os.path.join(app, 'docs/traceability.csv'))}
fm = read(os.path.join(app, 'parity/feature-matrix.csv'))
for r in fm:
    ev = trace.get(r['id'], '')
    r['baseline'] = 'Traccar v6.17.0 @45ae7321 (pinned)'
    r['test_evidence'] = ev
    r['status'] = 'PENDING-EVIDENCE' if (not ev or 'PENDING-' in ev) else 'IMPLEMENTED-TESTED'
    if r['id'] in overrides:
        r['status'] = overrides[r['id']]
write(os.path.join(app, 'parity/feature-matrix.csv'), fm, list(fm[0].keys()))

from collections import Counter
print('protocols:', Counter(r['status'] for r in rows))
print('features:', Counter(r['status'] for r in fm))
