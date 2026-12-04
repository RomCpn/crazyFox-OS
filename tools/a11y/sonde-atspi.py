# Sonde AT-SPI : lit les attributs de texte de chaque élément d'une fenêtre de foxshell, à chaque position,
# comme Orca. Repère les éléments qui font planter WebKitGTK 2.54 (bug WebKit 270354) sans lecteur d'écran
# ni voix. À lancer sur le PC de test, dans la session (environnement de foxshell), fenêtre ouverte :
#   python3 sonde-atspi.py "Réglages" /tmp/sonde.log   → FIN, ou PLANTE (élément noté « CRASH » dans le journal)
# Relancée après un plantage (la page se recharge), elle saute les éléments déjà notés. Un tableau qui change
# pendant la lecture (Gestionnaire de tâches) peut planter sans défaut fixe : relancer pour confirmer.
import gi, sys, os
gi.require_version("Atspi", "2.0")
from gi.repository import Atspi
title, logf = sys.argv[1], sys.argv[2]
bad = set(l.split()[1] for l in open(logf) if l.startswith("CRASH")) if os.path.exists(logf) else set()
log = open(logf, "a", buffering=1)
cur = [None]
def desc(o):
    try: return f"{o.get_role_name()} '{(o.get_name() or '')[:40]}' attrs={dict(o.get_attributes() or {}).get('class','')[:40]}"
    except Exception as e: return f"? {e}"
def walk(o, path, depth=0):
    if depth > 50 or path in bad: return True
    try: n = o.get_child_count()
    except Exception: return False
    t = None
    try: t = o.get_text_iface()
    except Exception: pass
    if t:
        try:
            cnt = Atspi.Text.get_character_count(o); txt = Atspi.Text.get_text(o, 0, cnt)
        except Exception: cnt, txt = 0, ""
        cur[0] = f"{path} {desc(o)} {txt[:60]!r}"
        for off in range(0, cnt + 1):
            try: Atspi.Text.get_attribute_run(o, off, True)
            except Exception as e:
                log.write(f"CRASH {cur[0]} off={off}\n"); return False
    for i in range(n):
        try: c = o.get_child_at_index(i)
        except Exception: return False
        if c and not walk(c, f"{path}/{i}", depth + 1): return False
    return True
def find():
    d = Atspi.get_desktop(0)
    for i in range(d.get_child_count()):
        a = d.get_child_at_index(i)
        if a and a.get_name() == "foxshell":
            for j in range(a.get_child_count()):
                w = a.get_child_at_index(j)
                if w and title in (w.get_name() or ""): return w
w = find()
if not w: print("fenêtre introuvable"); sys.exit(2)
ok = walk(w, "w")
print("FIN" if ok else "PLANTE")
