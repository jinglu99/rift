import hashlib,os,re,subprocess,zipfile,sys
K=os.path.join(os.path.dirname(os.path.abspath(__file__)), ''); C=sys.argv[1]
L=open(K+'digests.txt').read().split('\n'); assert L[0]==C
for l in L[1:]:
    if not l: continue
    h,n=l.split('  '); b=open(K+'pkg/'+n,'rb').read(); ok=hashlib.sha256(b).hexdigest()==h
    has='-' 
    if n.startswith('rift-server') or n.startswith('riftd'): has=C.encode() in b
    print('校验和',ok,'提交号',has,n)
s=subprocess.run(['shasum','-a','256','-c','SHA256SUMS'],cwd=K+'pkg',capture_output=True,text=True); print(s.stdout.strip().split('\n')[-3:],s.returncode)
z=zipfile.ZipFile(K+'pkg/rift-0.1.10-test-android-arm64.apk'); print('安卓包里的节点有提交号',[n for n in z.namelist() if n.endswith('.so') and C.encode() in z.read(n)])
