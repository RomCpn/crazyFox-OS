// Réglages par défaut de Firefox pour CrazyFox (petites machines). Chacun peut les changer (about:config).
// Moins de processus : sur 2 Go de mémoire, l'isolation par site (Fission) et 8 processus de contenu
// suffisent à saturer la mémoire.
pref("fission.autostart", false);
pref("dom.ipc.processCount", 2);
pref("dom.ipc.processPrelaunch.enabled", false);
pref("browser.tabs.unloadOnLowMemory", true);
pref("browser.sessionhistory.max_total_viewers", 0);
// Page de nouvel onglet sobre : ni météo, ni contenus sponsorisés.
pref("browser.newtabpage.activity-stream.showWeather", false);
pref("browser.newtabpage.activity-stream.system.showWeather", false);
pref("browser.newtabpage.activity-stream.showSponsored", false);
pref("browser.newtabpage.activity-stream.showSponsoredTopSites", false);
