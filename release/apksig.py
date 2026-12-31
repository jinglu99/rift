import hashlib, struct, subprocess, sys, tempfile, os
u32=lambda b,o=0: struct.unpack_from('<I',b,o)[0]
def seq(b):
    o=0; out=[]
    while o<len(b):
        n=u32(b,o); out.append(b[o+4:o+4+n]); o+=4+n
    return out
def run(p):
    d=open(p,'rb').read()
    e=d.rfind(b'PK\x05\x06'); cd=u32(d,e+16)
    assert d[cd-16:cd]==b'APK Sig Block 42'
    size=struct.unpack_from('<Q',d,cd-24)[0]; start=cd-size-8
    o=start+8; blocks={}
    while o<cd-24:
        n=struct.unpack_from('<Q',d,o)[0]; blocks[u32(d,o+8)]=d[o+12:o+8+n]; o+=8+n
    print(os.path.basename(os.path.dirname(os.path.dirname(p))), hashlib.sha256(d).hexdigest(), 'blocks', [hex(k) for k in blocks])
    signer=seq(seq(blocks[0x7109871a])[0])[0]
    n=u32(signer); signed=signer[4:4+n]; rest=signer[4+n:]
    n=u32(rest); sigs=seq(rest[4:4+n]); pub=rest[4+n:]; pub=pub[4:4+u32(pub)]
    parts=[]; o=0
    for _ in range(2):
        n=u32(signed,o); parts.append(signed[o+4:o+4+n]); o+=4+n
    cert=seq(parts[1])[0]
    print(' cert', hashlib.sha256(cert).hexdigest())
    eocd=bytearray(d[e:]); struct.pack_into('<I',eocd,16,start)
    chunks=[]
    for part in (d[:start],d[cd:e],bytes(eocd)):
        for i in range(0,len(part),1<<20):
            c=part[i:i+(1<<20)]; chunks.append(hashlib.sha512(b'\xa5'+struct.pack('<I',len(c))+c).digest())
    top=hashlib.sha512(b'\x5a'+struct.pack('<I',len(chunks))+b''.join(chunks)).digest()
    for x in seq(parts[0]):
        if u32(x) in (0x0104,): print(' content', 'ok' if x[8:8+u32(x,4)]==top else 'BAD')
    with tempfile.TemporaryDirectory() as t:
        w=lambda n,b: open(os.path.join(t,n),'wb').write(b)
        w('c',cert); w('p',pub); w('d',signed)
        pem=subprocess.run(['openssl','x509','-inform','DER','-in',t+'/c','-pubkey','-noout'],capture_output=True).stdout; w('k',pem)
        der=subprocess.run(['openssl','pkey','-pubin','-in',t+'/k','-outform','DER'],capture_output=True).stdout
        print(' key matches cert', der==pub)
        for x in sigs:
            a=u32(x); w('s',x[8:8+u32(x,4)])
            r=subprocess.run(['openssl','dgst','-sha512','-verify',t+'/k','-signature',t+'/s',t+'/d'],capture_output=True,text=True)
            print(' sig',hex(a),(r.stdout+r.stderr).strip()[:80])
for p in sys.argv[1:]: run(p)
