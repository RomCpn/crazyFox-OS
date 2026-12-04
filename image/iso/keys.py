#!/usr/bin/env python3
"""Tape du texte dans la VM de test de l'ISO (moniteur QEMU du conteneur crazyfox-iso-vm).

  python3 image/iso/keys.py us 'texte\\n'      disposition américaine
  python3 image/iso/keys.py fr 'texte\\n'      disposition AZERTY
  python3 image/iso/keys.py raw tab tab ret    noms de touches QEMU
"""
import subprocess
import sys

US = {' ': 'spc', '/': 'slash', '.': 'dot', '-': 'minus', ';': 'semicolon', '|': 'shift-backslash', '>': 'shift-dot',
      '<': 'shift-comma', '*': 'shift-8', '"': 'shift-apostrophe', "'": 'apostrophe', '_': 'shift-minus', ':': 'shift-semicolon',
      '=': 'equal', '&': 'shift-7', '$': 'shift-4', '(': 'shift-9', ')': 'shift-0', ',': 'comma', '\n': 'ret', '+': 'shift-equal',
      '#': 'shift-3', '^': 'shift-6'}
FR = {' ': 'spc', '-': '6', '/': 'shift-dot', '.': 'shift-comma', ':': 'dot', ',': 'm', ';': 'comma', '\n': 'ret', '_': '8',
      '=': 'equal', '"': '3', "'": '4', '(': '5', ')': 'minus', '*': 'backslash', '!': 'slash', '&': '1', '<': 'less', '>': 'shift-less', '|': 'alt_r-6', '$': 'bracket_right', '?': 'shift-m', '+': 'shift-equal', '%': 'shift-apostrophe', '[': 'alt_r-5', ']': 'alt_r-minus'}
# Chiffres : Maj + rangée du haut en AZERTY.
FR.update({str(d): f'shift-{d}' for d in range(10)})
FR_SWAP = {'a': 'q', 'q': 'a', 'z': 'w', 'w': 'z', 'm': 'semicolon'}


def keys_for(layout, text):
    out = []
    for ch in text:
        if ch.isalpha():
            k = FR_SWAP.get(ch.lower(), ch.lower()) if layout == 'fr' else ch.lower()
            out.append(('shift-' if ch.isupper() else '') + k)
        elif ch.isdigit():
            out.append(('shift-' if layout == 'fr' else '') + ch)
        else:
            out.append((FR if layout == 'fr' else US)[ch])
    return out


layout = sys.argv[1]
keys = sys.argv[2:] if layout == 'raw' else keys_for(layout, sys.argv[2].encode().decode('unicode_escape'))
# Une touche toutes les 40 ms, connexion gardée ouverte : sinon le relâchement se perd (répétition infinie).
script = 'for k in ' + ' '.join(keys) + '; do echo "sendkey $k"; sleep 0.04; done; sleep 1'
subprocess.run(['docker', 'exec', 'crazyfox-iso-vm', 'sh', '-c', f'({script}) | socat - UNIX-CONNECT:/w/monitor.sock >/dev/null'])
