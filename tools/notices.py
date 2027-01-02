# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# Rewrites the table of THIRD_PARTY_NOTICES.md from built program files:
#   go build -o /tmp/cc . && GOOS=windows go build -o /tmp/cc.exe .
#   python3 tools/notices.py . /tmp/cc /tmp/cc.exe
import os,subprocess,re,glob,sys
root=sys.argv[1]; exes=sys.argv[2:]
deps={}
for exe in exes:
    for l in subprocess.check_output(['go','version','-m',exe]).decode().splitlines():
        f=l.split()
        if f and f[0]=='dep': deps[f[1]]=f[2]
modcache=subprocess.check_output(['go','env','GOMODCACHE']).decode().strip()
def esc(p): return re.sub(r'[A-Z]',lambda m:'!'+m.group(0).lower(),p)
fix={'github.com/cloudsoda/sddl':'LGPL-3.0','github.com/zeebo/blake3':'CC0-1.0'}
rows=[]
for path in sorted(deps):
    ver=deps[path]; d=os.path.join(modcache,esc(path)+'@'+ver)
    t=''.join(open(f,errors='ignore').read() for f in glob.glob(d+'/*') if re.match(r'(LICEN[CS]E|COPYING)',os.path.basename(f),re.I)).lower()
    lic=('Apache-2.0' if 'apache license' in t else 'MPL-2.0' if 'mozilla public license' in t else 'ISC' if 'isc license' in t or 'permission to use, copy, modify, and/or distribute' in t else 'MIT' if 'permission is hereby granted, free of charge' in t else ('BSD-3-Clause' if ('neither the name' in t or 'names of its' in t) else 'BSD-2-Clause') if 'redistribution and use in source and binary forms' in t else 'see the module')
    rows.append((path,ver,fix.get(path,lic)))
p=os.path.join(root,'THIRD_PARTY_NOTICES.md')
s=open(p).read()
head=s[:s.index('| Module | Version | License |')]
head=head.replace("This list is made from the program file with `go version -m`","This list is made from the program files for Windows and Linux with `go version -m`")
out=head+"| Module | Version | License |\n|---|---|---|\n"+''.join(f"| {a} | {b} | {c} |\n" for a,b,c in rows)
open(p,'w').write(out)
print(len(rows), [r for r in rows if r[2]=='see the module'])
