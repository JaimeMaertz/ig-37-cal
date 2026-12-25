import sys, numpy as np
N=1<<22; fs=1e8
def refine(x,t,f0,span):
    best=None
    for it in range(4):
        fsr=np.linspace(f0-span,f0+span,41)
        v=[abs(np.dot(x,np.exp(-2j*np.pi*f*t))) for f in fsr]
        f0=fsr[int(np.argmax(v))]; span/=10
    return f0
def fit(x,t,freqs):
    cols=[];
    for f in freqs: cols+= [np.cos(2*np.pi*f*t), np.sin(2*np.pi*f*t)]
    A=np.stack(cols,1); c,*_=np.linalg.lstsq(A,x,rcond=None)
    # represent each as amplitude*cos(wt+phi): a cos + b sin = r cos(wt - atan2(b,a))
    return [(np.hypot(c[2*i],c[2*i+1]), -np.arctan2(c[2*i+1],c[2*i])) for i in range(len(freqs))]
for f in sys.argv[1:]:
    x=np.loadtxt(f, delimiter=',', skiprows=12, usecols=1, max_rows=N); x-=x.mean()
    x=x[::50]; t=np.arange(len(x))*50/fs   # 2 MS/s is plenty for fitting tones <60k (aliases don't hit these exact freqs)
    fp=refine(x,t,19002,10); fa=refine(x,t,1003,10)
    (Am,pm),(Ap,pp),(Al,pl),(Au,pu),(Ac,pc)=fit(x,t,[fa,fp,2*fp-fa,2*fp+fa,2*fp])
    # model: M cos(wa t+pm); DSB = D cos(wa t+pd) * cos(2wp t + beta) -> lower phase beta-pd, upper beta+pd (both amp D/2)
    beta=(pl+pu)/2; pd=(pu-pl)/2
    # pilot cos(wp t + pp): ideal carrier is cos(2wp t + 2pp) up to sign (sin convention -> 2*(pp+pi/2)-pi/2... use sin conv)
    # sin conv: pilot sin(wp t+g) = cos(wp t+g-pi/2) => g=pp+pi/2; ideal sub sin(2wp t+2g)=cos(2wp t+2g-pi/2)
    ideal=2*(pp+np.pi/2)-np.pi/2
    # beta, pd only defined mod pi jointly; pick branch that makes D phase closest to M phase or M+pi
    def wrap(a): return (a+np.pi)%(2*np.pi)-np.pi
    dphi=wrap(beta-ideal); 
    if abs(dphi)>np.pi/2: dphi=wrap(dphi-np.pi); pd=pd+np.pi
    D=(Al+Au)  # D amplitude (each sideband D/2)
    g=D/Am; alpha=wrap(pd-pm)   # alpha ~0 => D in phase with M (L dominant); ~pi => R dominant
    De = D*np.cos(dphi)*np.exp(1j*alpha)  # what a perfect decoder recovers for L-R
    Lo=abs(Am+De)/2; Ro=abs(Am-De)/2
    print(f"== {f}: fp={fp:.2f} fa={fa:.2f}  M={Am*1000:.0f}mV D={D*1000:.0f}mV  D/M={20*np.log10(g):+.2f} dB  "
          f"carrier phase err={np.degrees(dphi):+.2f} deg  audio M-vs-D phase={np.degrees(alpha):+.2f} deg  sideband imbalance={20*np.log10(Au/Al):+.2f} dB  38k leak={20*np.log10(Ac/Am):.1f} dB")
    print(f"     predicted decode: L={Lo*1000:.0f} R={Ro*1000:.0f}  L/R={20*np.log10(Lo/Ro):+.1f} dB")
