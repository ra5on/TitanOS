# Btrfs-Volumes und Snapshots

Btrfs-Spiegel gibt es seit `v0.1.0-beta.3`, weitere Profile und das Hinzufügen
und Entfernen von Platten seit 0.29.0.

Unter **Speicher → Volume anlegen** `btrfs` und eines der Profile wählen:

| Profil | Platten | Kopien | darf ausfallen |
|---|---|---|---|
| RAID 1 | ab 2 | 2 | 1 Platte |
| RAID 1 (3 Kopien), `raid1c3` | ab 3 | 3 | 2 Platten |
| Einzeln, `single` | ab 1 | 1 (Metadaten doppelt auf jeder Platte) | keine |

Die Bestätigung löscht alle ausgewählten Platten. Daten und Metadaten verteilt
Btrfs selbst; darunter liegt kein mdadm-Array. Anders als bei mdadm werden
Platten unterschiedlicher Größe ausgenutzt, soweit jede Kopie eines Blocks auf
einer anderen Platte Platz findet (zum Beispiel RAID 1 aus 4 + 4 + 8 TB ergibt
8 TB). Der Anlegen-Dialog zeigt den so geschätzten Platz. TitanOS lässt wie bei
mdadm 128 MiB Reserve und speichert die Dateisystem-UUID statt eines
wechselnden Gerätenamens; in `volumes.json` stehen zusätzlich `profile` und
`devices` (die erwartete Zahl der Platten). Fehlen die Felder, ist es ein
Spiegel aus zwei Platten wie vor 0.29.0.

Bestehende ext4-/XFS-Volumes werden nicht umgewandelt. Neue VM-Verzeichnisse
erhalten das Btrfs-NOCOW-Attribut; ihre neu angelegten virtuellen Platten
vermeiden damit doppeltes Copy-on-Write. Für diese Dateien entfallen die
Btrfs-Datenprüfsummen.

## Platten hinzufügen, entfernen, Profil ändern (ab 0.29.0)

- **Platte hinzufügen** bei einem vollständigen Volume: Die Platte kommt per
  `btrfs device add` dazu, danach verteilt `btrfs balance` die Daten neu. Im
  Dialog lässt sich dabei das Profil wechseln, etwa von RAID 1 auf drei Kopien.
  Fehlt dem Volume eine Platte, wird sie stattdessen ersetzt (siehe unten).
- **Platte entfernen** (Kreuz an einem Mitglied, nur bei vollständigem Volume
  und nur, wenn das Profil danach noch genug Platten hat): `btrfs device
  remove` verschiebt zuerst alle Daten auf die übrigen Platten. TitanOS prüft
  vorher, dass die belegten Daten mit 5 % Reserve auf die übrigen Platten
  passen, löscht die Platte danach und meldet das Ergebnis
  (`volume_disk_removed` bzw. `volume_disk_remove_failed`).
- **Profil ändern** ohne neue Platte (`PUT /api/v1/storage/volumes/{name}/profile`):
  eine Balance mit `-dconvert`/`-mconvert` und dem Filter `soft`, damit schon
  umgewandelte Blöcke nicht noch einmal geschrieben werden. Weniger Kopien
  zeigen vorher eine Warnung.

Während einer Balance oder einer Entfernung steht das Volume auf „Umbau“
(`reshaping`) mit Fortschritt aus `btrfs balance status`. App-Updates, Wartung
und andere Speicheränderungen warten so lange. Profil und Plattenzahl werden in
`volumes.json` geschrieben, sobald die Platte zum Dateisystem gehört bzw. das
Umwandeln beginnt. Eine Balance läuft im Kernel und überlebt einen Neustart von
titand; nach einem NAS-Neustart setzt Btrfs sie beim Einbinden selbst fort. Ein
Entfernen bricht bei einem NAS-Neustart ab; die Platte bleibt dann Mitglied und
das Volume vollständig.

Ein Volume ohne zweite Kopie (`single`) wird mit fehlender Platte nicht
eingebunden: Es wartet, bis alle Platten wieder da sind.

Ein verschlüsseltes Btrfs-Volume hat je Platte einen eigenen LUKS2-Container mit
demselben Passwort; Platte hinzufügen und Ersetzen verlangen dieses Passwort.
Einzelheiten in [ENCRYPTION.md](ENCRYPTION.md).

Ältere App-Versionen (Rückweg auf 0.28.x) kennen nur Spiegel aus zwei Platten:
Ein Volume mit einer oder drei Platten zeigen sie als degradiert bzw. lassen es
nicht löschen; ein einzelnes Volume binden sie nach drei Minuten degradiert ein.
Daten gehen dabei nicht verloren.

## Snapshots

Auf der Volume-Kachel **Snapshots** öffnen und einen Namen vergeben
(Buchstaben, Ziffern, `_` und `-`, höchstens 64 Zeichen). Ein Snapshot ist
schreibgeschützt und liegt in `.titanos/snapshots/<name>` auf demselben Volume.
Er teilt sich die unveränderten Datenblöcke mit dem Original. Er schützt weder
vor dem Verlust beider Platten noch ersetzt er ein externes Backup.

Vor einem konsistenten Stand laufende Datenbanken und VMs sauber stoppen.
Btrfs-Snapshots sind nicht rekursiv: verschachtelte Subvolumes, etwa von Docker,
werden nicht mitgesichert. Freier Speicher wird von Volume und Snapshots
zusammen verbraucht; alte Snapshots rechtzeitig entfernen.

**Als neuen Ordner wiederherstellen** erstellt eine beschreibbare Kopie unter
`/mnt/<volume>/restored/<snapshot>`. Das laufende Volume und vorhandene
Wiederherstellungen werden niemals überschrieben. Der konkrete Pfad erscheint
nach dem Vorgang. Administratoren können benötigte Dateien über das NAS-Terminal
oder SSH zurückkopieren und dabei deren Rechte erhalten. Der Wiederherstellungs-
Ordner bleibt geschützt und wird nicht automatisch als Freigabe veröffentlicht.
Löschen eines Snapshots fragt mit einem einfachen Bestätigungsdialog nach; die Oberfläche schickt den Namen selbst.

## Prüfen und eine fehlende Platte ersetzen

Die Volume-Prüfung startet einen Btrfs-Scrub. Nicht korrigierbare Fehler werden
als Fehlerzähler angezeigt; ein Scrub ist kein Ersatz für ein Backup.

Mit einer fehlenden Platte bindet TitanOS ein Volume mit mindestens zwei Kopien
nach drei Minuten degradiert ein. Unter **Platte hinzufügen** eine mindestens
ausreichend große Ersatzplatte auswählen und das Löschen bestätigen. TitanOS
verwendet `btrfs replace`, damit die Kopien erhalten bleiben. Die bisherige,
entfernte Platte nicht gleichzeitig wieder anschließen. Hot-Spares gibt es bei
Btrfs nicht.

**Kopien danach:** Solange zu wenige Platten für das Profil da sind, legt Btrfs
neue Blockgruppen ohne zweite Kopie an (`single`). `btrfs replace` lässt sie so
und legt selbst noch welche an, darunter die System-Blockgruppe, ohne die sich
das Dateisystem nicht mehr lesen lässt. Nach dem Ersetzen vergleicht titand
deshalb die Profile (`btrfs filesystem df`) mit dem des Volumes und startet,
wenn Blockgruppen mit weniger Kopien da sind, eine Balance mit
`-dconvert=<profil>,soft -mconvert=<profil>,soft`. Das gilt auch, wenn titand
inzwischen neu gestartet wurde oder die alte Platte nach einem Neustart einfach
wieder da ist. Während der Balance steht das Volume auf „Umbau“. Bleiben danach
Blockgruppen ohne alle Kopien übrig (meist fehlt freier Platz), ist es
„Eingeschränkt“ (`degraded` mit `unmirrored`), es gibt die Meldung
`volume_unmirrored`, und titand versucht es nach 24 Stunden erneut; „Kopien
jetzt anlegen“ startet die Balance sofort.

**Die alte Platte kommt zurück:** Ist das Volume noch ohne sie eingebunden, benutzt
der Kernel sie nicht, auch wenn `btrfs filesystem show` sie wieder nennt; das
Volume bleibt „Eingeschränkt“ (`writeable` unter `/sys/fs/btrfs/<uuid>/devinfo`),
und eine Balance ist erst nach dem nächsten Einbinden möglich, also nach einem
Neustart des NAS. Danach trägt die Platte noch ihren alten Stand. Btrfs erkennt
veraltete Blöcke an Prüfsummen und Generation und erneuert sie beim Lesen; erst
eine **Prüfung (Scrub)** erneuert alle. TitanOS startet sie einmal von selbst,
nach der Balance oder gleich, wenn keine nötig ist (bei drei Platten mit RAID 1
fehlen keine Kopien, veraltet sind sie trotzdem). Bis sie ganz durchgelaufen ist,
steht das Volume auf „Prüfung“ oder „Eingeschränkt“ (`outdated`), nie auf „OK“;
es gibt die Meldungen `volume_outdated` und danach `volume_renewed` (oder
`volume_renew_errors`, wenn Fehler blieben). So lange lässt sich keine Platte
herausnehmen: Das Umkopieren könnte von VM-Platten die alte Kopie nehmen. Wird sie
abgebrochen, beginnt sie nach 24 Stunden oder einem Neustart von vorn.

Ob eine Platte etwas verpasst hat, liest titand vor dem Einbinden an der
Generation im Superblock jeder Platte ab (`btrfs inspect-internal dump-super`):
Jeder Commit schreibt sie auf alle benutzten Platten. Ein normaler Neustart und
eine Platte, die nur fehlte, solange das Volume nicht eingebunden war, lösen
deshalb keine Prüfung aus. Der Vermerk steht in `/config`, damit ihn ein Neustart
mitten in der Prüfung nicht verliert; er entfällt auch, wenn die Platte durch eine
neue ersetzt wird. Platten, die schon unter einer Version vor 2.07 zurückkamen
und seither eingebunden waren, erkennt titand nicht mehr: dort die Prüfung einmal
von Hand starten.

Dateien ohne Prüfsummen (NOCOW, also **VM-Platten** unter `vms/`) kann Btrfs nicht
unterscheiden: Lesezugriffe liefern dann je nach Prozess den alten oder den neuen
Inhalt, auch nach Prüfung und Balance. Mit VMs auf dem Volume die alte Platte
deshalb nicht wieder anschließen, sondern gelöscht als Ersatzplatte hinzufügen.
Ist sie schon wieder in Benutzung: VMs ausschalten, NAS herunterfahren, genau diese
Platte abziehen (Modell und Seriennummer stehen am Volume unter Speicher), starten und eine
leere Platte hinzufügen. Zieht man die andere ab, bleibt nur der alte Stand der
VM-Platten. „Platte tauschen“ ist dafür nicht der Weg.

**Vermerk zu den VMs** (`returned` in `volumes.json`, `storage/btrfs_returned.go`):
Welche Platte zurückkam (Geräte-ID, Modell, Seriennummer, Zeit, PARTUUID), bleibt
auch nach der Prüfung gespeichert und steht am Volume. Er endet,

- wenn die Platte neu aufgebaut ist: Das Volume ist vollständig, nichts läuft
  mehr, und unter ihrer Geräte-ID steht eine andere Partition. Ein nur begonnenes
  oder gescheitertes Ersetzen zählt nicht. War inzwischen noch eine andere Platte
  zurückgekehrt oder ersetzt worden, können alte Kopien weitergegeben sein; dann
  endet er nur von Hand. Meldung `volume_returned_rebuilt`.
- wenn ein Administrator „VMs geprüft oder wiederhergestellt“ bestätigt (nur in
  der Weboberfläche, `POST …/volumes/{name}/returned` mit den gezeigten Platten;
  kam inzwischen eine weitere zurück, wird abgelehnt). Die Platte bleibt danach
  als früher zurückgekehrt gespeichert, denn alte Kopien können noch darauf
  liegen: Kommt später eine andere zurück, sagt das eine eigene Meldung
  (`volume_outdated_again`), und beide stehen am Volume.

Solange er offen ist, lassen sich keine Platte herausnehmen und kein anderes
Profil wählen (`outdated_copies`): Beides kopiert Daten von einer beliebigen
Platte. Der Vermerk steht nur in `/config`: Nach dem Einspielen einer älteren
Konfigurationssicherung oder dem Übernehmen des Volumes auf einem anderen NAS ist
er weg.

**VMs starten solange nicht von selbst** (`vm/olddisks.go`, seit 2.07): Liegt eine
Platte, die Firmware-Einstellungen oder ein direkt benutztes Abbild einer VM auf
so einem Volume, lehnt `vm.Start` mit `vm_old_disks` ab, solange nicht eine Person
die Warnung auf der VM-Seite bestätigt hat (`acceptOldDisks`, zählt nur aus einer
Sitzung im Browser, nicht von Tokens, Assistent oder Home Assistant). Weil die
Ablehnung der Normalfall ist, gilt sie für jeden selbsttätigen Weg: Autostart und
Startreihenfolge nach dem Hochfahren, Zeitplan, Entsperren eines Volumes,
abgebrochenes Herunterfahren, Wiederanlauf nach einer App-Sicherung. Der Vermerk
entsteht vor dem Einbinden, also bevor ein Autostart das Volume sieht. Außerdem:

- Eine Meldung (`vm_old_disks`) nennt alle VMs, die deshalb aus blieben. Nach dem
  Abschließen startet nichts nachträglich, der Autostart gilt ab dem nächsten Start.
- Geplante Snapshots pausieren: Sie enthielten womöglich alte Daten und würden gute
  ältere verdrängen. Snapshots mit RAM wiederherstellen fragt wie ein Start nach.
- Was eine abgebrochene Sicherung in einem Overlay hinterließ, wird erst mit dem
  bestätigten Start in das Abbild übernommen.
- Eine App-Sicherung, die eine laufende VM anhalten und wieder starten müsste,
  beginnt nicht und nennt den Grund; die VM läuft weiter.

Nicht gesperrt sind **LXC und Docker**: TitanOS legt ihre Daten mit Prüfsummen an
(`chattr +C` gibt es nur für VM-Ordner), Btrfs erkennt alte Blöcke dort selbst und
nimmt die richtige Kopie. Ausnahme ist Software in einem Container, die sich selbst
Dateien ohne Prüfsummen anlegt (etwa QEMU-Abbilder in Docker oder das Journal von
systemd in LXC); das erkennt TitanOS nicht. iSCSI bietet TitanOS nicht an.

Das Abziehen und Ersetzen hilft nur eingeschränkt (am 22.12.2026 in einer Wegwerf-VM mit NOCOW-Dateien
durchgespielt, RAID 1 mit zwei und drei Platten, jede Kopie einzeln gelesen):

- Liefen seit der Rückkehr keine VMs, ist danach jede Kopie richtig. Neue
  Schreibzugriffe gehen auf beide Kopien, die andere Platte hat also immer den
  neuesten Stand.
- Liefen VMs, kann Schaden bleiben: Wer weniger als einen ganzen 4-KiB-Block
  schreibt, liest den Rest vorher, womöglich aus der alten Kopie, und schreibt
  das Gemisch auf **beide** Platten. Ebenso rechnet ein Gast mit alten Daten
  weiter. Kein Umbau macht das rückgängig: VM prüfen oder aus einem Backup
  wiederherstellen (ein vollständig neu geschriebenes Abbild ist auf beiden
  Kopien richtig).
- Kam vorher schon eine **andere** Platte zurück und wurde nur geprüft, halten
  beide Platten je einen Teil des neuesten Stands. Dann keine abziehen, sondern
  die VMs aus einem Backup wiederherstellen.
- Das Ersetzen braucht auf den übrigen Platten Platz für neue Blockgruppen. Sind
  sie fast ganz zugeteilt (`btrfs filesystem show`, `used`), bricht es mit
  „no space“ ab, das Volume bleibt „Eingeschränkt“; die Daten bleiben erhalten.
  titand nennt den Grund, sofort im Dialog (`replace_no_space`) oder später als
  Meldung (`volume_replace_no_space`, sonst `volume_replace_failed`); dafür läuft
  `btrfs replace start` mit `-B` im Hintergrund, denn der Status sagt nur
  „canceled“. Setzt der Kernel einen Ersatz nach einem Neustart selbst fort und
  der scheitert, steht der Grund nur im Kernelprotokoll. Gelöschter Platz zählt
  erst wieder als nicht zugeteilt, wenn Btrfs ganze leere Blöcke zurückgibt (in
  der Wegwerf-VM waren 3 Sekunden zu kurz, 45 genug). Nach einem Neustart steht ein
  gescheiterter Ersatz auf „suspended“ und Btrfs lehnt jeden neuen ab; titand
  bricht ihn deshalb vorher mit `btrfs replace cancel` ab.

**Nach Ersatz und Umbau** (`announceMembers`, seit 2.07): Der Kernel schreibt die
Btrfs-Kennung der neuen Platte erst, nachdem udev sie angesehen hat, und meldet
das nicht. `lsblk` zeigte sie deshalb bis zum nächsten Neustart ohne Dateisystem:
Das Volume blieb „eingeschränkt“, und die Platte galt nicht als sein Mitglied.
titand stößt udev jetzt für die Platten des Volumes an, sobald Ersatz oder
Balance beendet sind (nachgestellt und geprüft in einer VM, Kernel 6.12).

**Unterbrochener Ersatz** (`storage/btrfs_target.go`): Bis zum Ende trägt die neue
Platte die ID 0. War sie nach einem Abbruch immer dabei, macht der Kernel nach dem
Neustart richtig weiter. Fehlte sie einen Start lang, während auf das Volume
geschrieben wurde, macht er trotzdem an der alten Stelle weiter: Das vorher
Kopierte bleibt veraltet, bei VM-Platten für immer und ohne Fehlermeldung (am
22.12.2026 in einer Wegwerf-VM mit Kernel 6.14 belegt). titand vergleicht deshalb
vor dem Einbinden die Generationen, leert ein veraltetes Ziel und beginnt den
Aufbau von vorn. Geleert wird nur, wenn der Superblock die UUID des Volumes, die
ID 0 und eine ältere Generation nennt und die übrigen Platten allein, nur lesend
und ohne Änderung, einbindbar sind, genau ein Gerät vermissen und einen nicht
beendeten Ersatz melden. Ist etwas davon unklar, wird nichts gelöscht, das Volume
bleibt aus und die Meldung `volume_target_unclear` rät, die neue Platte
herauszunehmen. Bricht der Start genau nach dem Leeren ab, bleibt das Volume
eingeschränkt, bis die neue Platte noch einmal hinzugefügt wird.

Damit die Generationen etwas sagen, macht titand nach jedem eingeschränkten
Einbinden sofort einen Commit (`commitDegraded`). Das Einbinden selbst schreibt
keinen, und VM-Platten werden an Ort und Stelle überschrieben: Nach einem Absturz
vor dem ersten Commit sähe die fehlende Platte sonst aktuell aus (ebenfalls in der
Wegwerf-VM belegt). Offen bleibt der Fall, dass eine Platte im Betrieb ausfällt und
das NAS vor dem nächsten Commit (höchstens etwa 30 Sekunden) abstürzt.

**Zurückgekehrte Platte an Ort und Stelle neu aufbauen** (seit 2.08,
`storage/btrfs_rebuild.go`): Btrfs kann eine benutzte Platte nicht durch sich
selbst ersetzen. Ein Administrator beauftragt es deshalb am Volume („Platte leeren
und neu aufbauen“, nur im Browser, `POST …/volumes/{name}/returned/rebuild` mit der
gezeigten Platte, `DELETE` nimmt den Auftrag zurück). Geleert wird erst beim
nächsten Start des NAS direkt vor dem Einbinden, danach bindet titand das Volume
ohne sie ein und baut sie mit `btrfs replace` auf derselben Partition neu auf.

Beauftragen lässt es sich nur, wenn alles davon stimmt:

- Das Volume ist gespiegelt, unverschlüsselt, vollständig eingebunden, nichts läuft
  darauf, keine Kopie fehlt. Verschlüsselte Volumes lehnt titand ab
  (`rebuild_encrypted`): Dafür ist der Ablauf nicht belegt.
- Es kam nur **eine** Platte je zurück, auch früher bestätigte zählen
  (`rebuild_two_disks`).
- Die Platte ist eindeutig: PARTUUID, Seriennummer (Pflicht, nur einmal vorhanden),
  Modell, Geräte-ID und UUID des Dateisystems passen, alle Superblöcke sind lesbar.
- Eine Prüfung seit der Rückkehr, höchstens 35 Tage alt, lief auf allen Platten zu
  Ende, fand auf den übrigen nichts und ließ nirgends etwas Unlösbares
  (`rebuild_check_first`). Nach einem Neustart kann ihr Ergebnis weg sein, dann
  noch einmal prüfen.
- Die Fehlerzähler (`btrfs device stats`) der übrigen Platten stehen auf 0.
- Auf jeder übrigen Platte ist genug nicht zugeteilt: 3 × 1 GiB (bei kleinen Platten
  je ein Zehntel der Größe) + 64 MiB.
- Alle VMs auf dem Volume sind aus. Bis zum Neustart startet dort keine, auch nicht
  nach Bestätigung (`vm_rebuild_pending`).

Direkt vor dem Leeren prüft titand das alles noch einmal, statt der Prüfung die
Fehlerzähler, und zusätzlich, dass die übrigen Platten auf demselben Stand sind und
allein, nur lesend, einbindbar sind. Passt etwas nicht oder ist der Auftrag älter als
24 Stunden, wird nichts geleert, der Auftrag endet (`volume_not_rebuilt`) und das
Volume läuft wie vorher.

Der Stand steht vor jedem Schritt in `volumes.json` (`rebuild.state`):

| Stand | Bedeutung nach einem Absturz |
|---|---|
| `asked` | nichts geschehen; beim nächsten Start beginnt es von vorn |
| `erasing` | Leeren hatte vielleicht begonnen: neu prüfen und leeren. Geht das nicht sicher, bleibt das Volume aus (`volume_rebuild_stuck`), bis jemand den Auftrag zurücknimmt oder die Platte abzieht |
| `erased` | Platte ist leer: Ist sie eindeutig dieselbe und noch leer, beginnt der Aufbau ohne Wartezeit von selbst. War er schon im Gang, gilt „Unterbrochener Ersatz“; das Volume kommt dann erst nach der Wartezeit von 3 Minuten, weil der Kernel es bis dahin nur eingeschränkt einbinden würde |

Ab `erasing` bindet titand das Volume nie mit der alten Kopie ein, auch nicht, wenn beim
nächsten Start gerade die andere Platte fehlt. Ist der Aufbau
fehlerfrei fertig, enden Auftrag und Vermerk (`volume_returned_rebuilt`); mit Lese-
oder Schreibfehlern bleibt der Vermerk (`volume_rebuild_errors`). Schäden in VMs aus
der Zeit davor bleiben. Bis zum Ende fehlt eine Kopie: Bei zwei Platten darf die
andere nicht ausfallen, deshalb vorher ein Backup.

Geprüft am 22.12.2026 in einer VM mit dem Abbild von 2.05 und titand 2.08 (Kernel
6.12, zwei Platten): Platte im Betrieb abgezogen, weitergeschrieben (auch in eine
Datei ohne Prüfsummen), Rückkehr, Auftrag, Neustart, Neuaufbau. Danach startete das
NAS nur mit der neu aufgebauten Platte, alle Prüfsummen stimmten. Nicht geprüft:
echte Platten und ein Stromausfall während des Neuaufbaus.

Zum vollständigen Löschen müssen alle Mitglieder erreichbar sein.
Ein fehlendes Mitglied wird dabei nicht stillschweigend vergessen.

Der Test `scripts/smoke-storage.py` prüft diesen Ablauf in QEMU einschließlich
Neustarts, Plattenausfall, Ersatz und der Kopien danach. Ersatz, Rückkehr der
alten Platte, die Balance und die Prüfung danach sind außerdem am 22.12.2026 in einer Wegwerf-VM mit
dem Code von titand geprüft (Kernel 6.14, btrfs-progs 6.6.3, RAID 1 aus zwei
Platten; `TestBtrfsMirrorsAgainOnRealBtrfs`). Echte Platten, Stromausfälle und
defekte Sektoren sind damit noch nicht geprüft.

## Erweiterte Abläufe ab 0.16.0

Vorhandene Btrfs-Volumes (single, RAID 1, RAID1C3; alle Platten vorhanden,
nicht eingebunden) lassen sich nach lesender Vorschau registrieren; RAID0,
RAID5/6, RAID10 und halb umgewandelte Volumes werden abgelehnt. Der neue
Snapshot-Dateibrowser kopiert ausgewählte reguläre Dateien in neue Ordner;
Symlinks und interne Betriebsdaten bleiben ausgenommen. Wartungszeitpläne
erzeugen und inventarisieren eigene Snapshots; ihre bestätigte Aufbewahrung
löscht keine manuellen Kopien. Siehe [WORKFLOWS.md](WORKFLOWS.md).

## Ganze Ordner aus einem Snapshot wiederherstellen (ab 0.28.0)

Unter **Speicher → Verwalten → Snapshots** einen Snapshot wählen und neben
einem Ordner (oder für den gerade geöffneten Ordner) **Wiederherstellen …**
anklicken. Der Dialog bietet zwei Ziele:

- **An den ursprünglichen Ort:** Der Ordner wird rekursiv in den laufenden
  Ordner gleichen Pfads zurückgeführt; vorhandene Ordner werden
  zusammengeführt. Für Namen, die es dort schon gibt, gilt eine Regel wie im
  Kopierdialog: **Überspringen** (Standard), **Beide behalten** (`name (2).ext`)
  oder **Ersetzen**. Ersetzen tauscht nur Dateien bzw. Links gegeneinander aus
  und verlangt ein zusätzliches Häkchen, wenn etwas ersetzt würde. Ein Ordner
  wird nie gelöscht, um Platz zu machen; trifft ein Ordner auf eine Datei oder
  einen Link (oder umgekehrt), bleiben beide erhalten. Fehlt der Ordner oder
  fehlen schon seine Elternordner, werden sie aus dem Snapshot neu angelegt.
- **Als neuen Ordner daneben:** `<ordner> (<snapshot>)` neben dem Original,
  bei Bedarf `… (2)`. Der Elternordner muss noch existieren.

Vor dem Start zeigt eine Vorschau Dateien, Unterordner, Größe, Links,
ausgelassene Sondereinträge, das Ziel und die Zahl der Konflikte; sie schreibt
nichts, zählt höchstens zwei Minuten und bindet den Start an die
Btrfs-UUID des Snapshots. Geänderte Optionen lösen eine neue Vorschau aus.

Die Wiederherstellung läuft als Hintergrundauftrag (erst Zählen, dann
Kopieren) mit Fortschritt nach Dateien und Bytes. Sie erscheint im Snapshot-
Reiter und unter **Werkzeuge → Aufträge**, lässt sich abbrechen und meldet
Abschluss (`snapshot_restore_done`) oder Fehler (`snapshot_restore_failed`).
Es läuft höchstens eine Ordner-Wiederherstellung gleichzeitig. Solange sie
läuft, warten App-Updates und Wartungsaufträge; der verwendete Snapshot und
das Volume lassen sich nicht löschen. Der Start steht im Aktivitätsprotokoll
(Volume, Snapshot, Pfad, Ziel und Regel).

Sicherheit und Treue:

- Der Snapshot wird nur lesend geöffnet. Geschrieben wird ausschließlich im
  Zielordner; Pfade mit `..`, absolute Pfade, `.titanos`, `.recycle` und
  interne `.titanos-*`-Namen werden abgelehnt bzw. ausgelassen.
- Alle Zugriffe laufen über festgehaltene Verzeichnis-Deskriptoren mit
  `O_NOFOLLOW`. Symlinks werden auf keiner Seite verfolgt: Ein Symlink im
  Snapshot wird als Link wiederhergestellt, ein Symlink oder ein anderer Mount
  auf dem Weg zum Ziel führt zur Ablehnung.
- Jede Datei und jeder neue Ordner entsteht unter einem versteckten Namen
  (`.titanos-restore-….titanos-part`) und wird erst vollständig per
  `renameat2(RENAME_NOREPLACE)` veröffentlicht (bei „Ersetzen“ per
  atomarem Umbenennen über die alte Datei). Ein neuer Ordner daneben wird
  dadurch erst sichtbar, wenn er komplett ist.
- Besitzer, Gruppe, Rechte (einschließlich setuid/setgid), Zugriffs- und
  Änderungszeit sowie erweiterte Attribute einschließlich POSIX-ACLs werden
  übernommen. Dateien werden auf demselben Btrfs-Volume per Reflink
  (`FICLONE`) geklont und belegen keinen zusätzlichen Platz; ohne Reflink wird
  normal kopiert. Jede Datei wird vor der Veröffentlichung mit `fsync`
  gesichert.
- Vorhandene Ordner am ursprünglichen Ort behalten ihre eigenen Rechte und
  Zeiten.

Grenzen: Aufträge liegen nur im RAM (die letzten 20 beendeten bleiben
sichtbar) und überleben keinen titand-Neustart. Beim Abbruch oder Fehler
bleiben bereits zurückgeführte Dateien am ursprünglichen Ort erhalten; die
gerade geschriebene Datei bzw. der unfertige neue Ordner wird entfernt. Nach
einem Absturz können versteckte `.titanos-restore-*`-Reste liegen bleiben.
Hardlinks werden als getrennte Dateien wiederhergestellt; Geräte, Pipes und
Sockets werden ausgelassen. Verschachtelte Subvolumes sind im Snapshot leer
(siehe oben). Ohne Reflink-Unterstützung braucht die Kopie freien Platz; er
wird nicht vorab geprüft. Unit-Tests prüfen Pfadsicherheit, Konfliktregeln,
Metadaten und den Auftragsablauf auf einem gewöhnlichen Dateisystem; Reflinks
auf echtem Btrfs und große Bäume sind in QEMU bzw. auf echter Hardware noch
zu prüfen.
