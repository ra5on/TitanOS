# Aufbau von `backend/internal/api`

Erzeugt von `scripts/api-layout.py --write`; nicht von Hand ändern. Der Test
`scripts/tests/test_api_layout.py` schlägt fehl, wenn die Übersicht nicht
mehr stimmt.

Das Paket ist ein flacher Ordner. Was zusammengehört, zeigt der Dateiname:
Das erste Wort (bis zum ersten `_`) ist die Gruppe. Regeln dazu stehen in
`docs/rules/API.md` („Dateien im API-Paket“ und „Bereiche statt `s.opts`“).

| Gruppe | Dateien | Bereiche | Tests |
|---|---|---|---|
| about | `about.go` | `aboutArea` | 0 |
| access | `access.go` | `accountKeysArea`, `certificateArea`, `loginSettingsArea`, `sshArea` | 0 |
| account | `account.go`, `account_data.go`, `account_forget.go`, `account_picture.go` | – | 4 |
| activity | `activity.go` | `activityArea` | 1 |
| admission | `admission.go` | – | 0 |
| agent | `agent.go`, `agent_access.go`, `agent_actions.go`, `agent_assist.go`, `agent_cluster.go`, `agent_code.go`, `agent_docs.go`, `agent_env.go`, `agent_family54.go`, `agent_features.go`, `agent_foresight.go`, `agent_hamask.go`, `agent_initiative.go`, `agent_insight.go`, `agent_mail.go`, `agent_mcp.go`, `agent_media.go`, `agent_own.go`, `agent_pim.go`, `agent_pim_more.go`, `agent_pim_shared.go`, `agent_protect.go`, `agent_provider.go`, `agent_quick.go`, `agent_schedule.go`, `agent_settings.go`, `agent_snapshot.go`, `agent_tasks.go`, `agent_tools.go` | – | 0 |
| api | `api.go` | – | 1 |
| app | `app_access.go`, `app_icon.go`, `app_proxy.go` | `appAccessArea`, `appIconArea`, `appProxyArea` | 4 |
| appdevices | `appdevices.go` | `appsArea` | 1 |
| application | `application_restore.go` | – | 0 |
| appnotify | `appnotify.go` | `appNotifyArea` | 1 |
| appphotos | `appphotos.go` | `appPhotosArea` | 1 |
| apppim | `apppim.go` | `appPIMArea` | 1 |
| apps | `apps.go`, `apps_install.go` | `appStoreArea` | 1 |
| appvpn | `appvpn.go` | `appVPNArea` | 1 |
| appwatch | `appwatch.go`, `appwatch_rights.go` | – | 1 |
| area | `area_hooks.go` | – | 0 |
| auth | `auth.go`, `auth_area.go` | `authArea` | 1 |
| backup | `backup_coverage.go` | – | 2 |
| backups | `backups.go`, `backups_vmdisks.go` | `backupsArea` | 1 |
| backuptarget | `backuptarget.go` | `backupTargetArea` | 0 |
| bell | `bell_read.go` | – | 0 |
| calendar | `calendar.go`, `calendar_events.go`, `calendar_ics.go`, `calendar_reminders.go`, `calendar_tasks.go` | – | 4 |
| catalog | `catalog.go`, `catalog_actions.go`, `catalog_apps.go`, `catalog_areas.go`, `catalog_files.go`, `catalog_organize.go`, `catalog_problems.go`, `catalog_status.go` | – | 5 |
| cluster | `cluster.go` | `clusterArea` | 1 |
| configbackup | `configbackup.go` | `configBackupArea` | 0 |
| contacts | `contacts.go`, `contacts_groups.go`, `contacts_merge.go`, `contacts_photo.go`, `contacts_suggest.go`, `contacts_vcf.go` | – | 2 |
| craft | `craft_replace.go` | – | 1 |
| dashboard | `dashboard_background.go` | – | 1 |
| devices | `devices.go`, `devices_profile.go` | `pimArea`, `profileArea` | 3 |
| diagnose | `diagnose.go` | `diagnoseArea` | 0 |
| disclaimer | `disclaimer.go` | `disclaimerArea` | 1 |
| docker | `docker.go`, `docker_opens.go`, `docker_resources.go` | `dockerArea`, `dockerOpensArea`, `terminalArea` | 3 |
| energy | `energy.go` | `energyArea`, `powerScheduleArea` | 0 |
| fans | `fans.go` | `fansArea` | 0 |
| file | `file_download.go`, `file_media.go`, `file_tools.go`, `file_view_preferences.go` | – | 3 |
| files | `files.go` | `filesArea` | 0 |
| firewall | `firewall.go` | `firewallArea` | 1 |
| ha | `ha_area.go`, `ha_connections.go`, `ha_storage.go` | `haArea` | 3 |
| healthreport | `healthreport.go` | `healthReportArea` | 1 |
| homeassistant | `homeassistant.go`, `homeassistant_mqtt.go`, `homeassistant_telemetry.go`, `homeassistant_undo.go` | – | 3 |
| hwcheck | `hwcheck.go` | `hwcheckArea` | 1 |
| inprocess | `inprocess.go` | – | 0 |
| intel | `intel_gpu.go` | `intelGucArea`, `uasQuirksArea` | 1 |
| ipv64 | `ipv64.go`, `ipv64_area.go` | `ipv64Area` | 1 |
| kyce | `kyce_agent.go`, `kyce_agent_links.go`, `kyce_agent_projects.go`, `kyce_agent_routes.go`, `kyce_agent_schedule.go`, `kyce_agent_tools.go`, `kyce_app_approvals.go`, `kyce_app_assist.go`, `kyce_app_invite.go`, `kyce_app_rights.go`, `kyce_app_trash.go`, `kyce_hamcp.go`, `kyce_helpers.go`, `kyce_layer.go`, `kyce_phones.go` | `kyceArea` | 12 |
| letsencrypt | `letsencrypt.go` | `ddnsArea`, `letsEncryptArea` | 1 |
| lifecycle | `lifecycle.go` | – | 1 |
| login | `login_accounts.go`, `login_appearance.go`, `login_device.go` | `loginLookArea` | 2 |
| lxc | `lxc.go` | `lxcArea` | 1 |
| mcp | `mcp.go`, `mcp_examples.go`, `mcp_pim.go`, `mcp_tools.go` | – | 3 |
| media | `media.go` | `mediaArea` | 0 |
| memory | `memory_policy.go` | `memoryArea` | 0 |
| monitoring | `monitoring_export.go` | – | 0 |
| netbird | `netbird.go` | `netbirdArea` | 0 |
| network | `network.go` | `networkArea`, `timezoneArea` | 0 |
| notes | `notes.go`, `notes_workspace.go` | `notesArea` | 3 |
| notifications | `notifications.go` | `accountNotifyArea`, `notifyArea` | 0 |
| nvidia | `nvidia.go` | `nvidiaArea` | 0 |
| nvr | `nvr.go`, `nvr_events.go`, `nvr_exports.go`, `nvr_faces.go`, `nvr_live.go`, `nvr_ptz.go`, `nvr_recordings.go` | `nvrArea` | 12 |
| openapi | `openapi.go` | – | 0 |
| operations | `operations.go` | `maintenanceArea`, `monitoringArea` | 1 |
| order | `order_preferences.go` | – | 1 |
| passkeys | `passkeys.go` | – | 1 |
| personal | `personal_agent_facts.go`, `personal_agent_loop.go`, `personal_agent_net.go`, `personal_agent_proof.go`, `personal_agent_tools.go`, `personal_agent_web.go`, `personal_approvals.go`, `personal_backup.go`, `personal_cloud.go`, `personal_injection.go`, `personal_insight.go`, `personal_mail_digest.go`, `personal_memory_rank.go`, `personal_monitor.go`, `personal_notes_tools.go`, `personal_pim_invite.go`, `personal_pim_mail.go`, `personal_pim_model.go`, `personal_pim_native.go`, `personal_pim_secret.go`, `personal_policy.go`, `personal_research.go`, `personal_run_journal.go`, `personal_search.go`, `personal_shares.go`, `personal_store.go`, `personal_tuning.go`, `personal_unattended.go` | – | 2 |
| pim | `pim_cache.go`, `pim_data.go`, `pim_live.go`, `pim_share.go` | `pimDataArea`, `pimLiveArea` | 5 |
| plugins | `plugins.go` | `pluginsArea` | 1 |
| power | `power_button.go`, `power_container.go` | `powerButtonArea` | 1 |
| preferences | `preferences.go` | `prefsArea` | 0 |
| processes | `processes.go` | `processesArea` | 1 |
| public | `public_routes.go` | – | 0 |
| reach | `reach_addresses.go` | – | 1 |
| register | `register_accounts.go`, `register_backups.go`, `register_docker.go`, `register_files.go`, `register_hardware.go`, `register_homeassistant.go`, `register_login.go`, `register_lxc.go`, `register_network.go`, `register_notes.go`, `register_notifications.go`, `register_pim.go`, `register_plugins.go`, `register_preferences.go`, `register_remote.go`, `register_shares.go`, `register_storage.go`, `register_system.go`, `register_terminal.go`, `register_tmail.go`, `register_usb.go`, `register_vms.go` | – | 1 |
| replication | `replication.go` | `replicationArea` | 0 |
| retired | `retired.go` | – | 1 |
| scripts | `scripts.go` | `scriptsArea` | 1 |
| server | `server_core.go` | – | 0 |
| services | `services.go` | `servicesArea` | 1 |
| session | `session_lock.go` | – | 1 |
| share | `share_data.go` | – | 2 |
| shares | `shares.go` | `sharesArea` | 1 |
| snapshot | `snapshot_folders.go` | – | 1 |
| speech | `speech.go` | – | 1 |
| startup | `startup.go` | `startupArea` | 0 |
| storage | `storage.go`, `storage_crypt.go` | `storageArea`, `storageCryptArea` | 5 |
| sysdata | `sysdata.go` | `sysDataArea` | 1 |
| system | `system.go` | `powerArea`, `systemArea` | 0 |
| tailscale | `tailscale.go` | `tailscaleArea` | 0 |
| terminal | `terminal_console.go` | – | 1 |
| tmail | `tmail.go`, `tmail_messages.go`, `tmail_unified.go` | `tmailArea` | 3 |
| tokens | `tokens.go` | `tokensArea` | 2 |
| tool | `tool_env.go` | – | 0 |
| ui | `ui.go` | – | 1 |
| update | `update.go` | `updateArea` | 0 |
| ups | `ups.go` | `upsArea` | 0 |
| usb | `usb.go` | `usbArea` | 0 |
| users | `users.go` | `usersArea` | 1 |
| viewer | `viewer.go` | `viewerArea` | 1 |
| vm | `vm_snapshots.go` | – | 5 |
| vms | `vms.go` | `vmsArea` | 0 |
| volume | `volume_checks.go` | `volumeUseArea` | 1 |
| webapps | `webapps.go` | `webappsArea` | 1 |
| webdav | `webdav.go` | `davArea` | 1 |
| webpush | `webpush.go` | `pushArea` | 1 |
| wireguard | `wireguard.go` | `wireGuardArea` | 1 |
