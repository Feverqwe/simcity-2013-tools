package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	offlineOption       = "offline"
	offlineMod          = "000_Codex_Offline_Mode.package"
	offlineWithIntroMod = "000_Codex_Offline_Mode_Skip_Intro.package"
	offlineReceiptName  = ".simcity-2013-offline.sha256"
)

var (
	updaterScript  = resourceID{0x67771f5c, 0x40464200, 0xa9a16769}
	sharedUIScript = resourceID{0x67771f5c, 0x40464200, 0x7d14be70}
)

func readOfflineReceipt(path string) (name, hash string, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 256 {
		return "", "", fmt.Errorf("invalid offline package receipt: %s", path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	fields := strings.Fields(string(content))
	if len(fields) != 2 || !validSetupHash(fields[0]) || fields[1] != offlineMod && fields[1] != offlineWithIntroMod {
		return "", "", fmt.Errorf("invalid offline package receipt: %s", path)
	}
	return fields[1], fields[0], nil
}

func planOfflineChanges(data string, selected, skipIntro bool) ([]setupFileChange, error) {
	receiptPath := filepath.Join(data, offlineReceiptName)
	receiptBefore, err := setupFileState(receiptPath)
	if err != nil {
		return nil, err
	}
	// The first portable preview wrote these packages without a receipt.
	owned := map[string]string{
		offlineMod:          "3c07b54882560cab005bda39b2dac6abd6f323ee47bf68a14d2eccec81a5be33",
		offlineWithIntroMod: "0bf21210aab3abe63295c0721d3cd6a395fcb57d9f38027984c72e686b7e45b7",
	}
	if receiptBefore != "" {
		name, hash, err := readOfflineReceipt(receiptPath)
		if err != nil {
			return nil, err
		}
		owned[name] = hash
	}

	var target string
	if selected {
		target = offlineMod
		if skipIntro {
			target = offlineWithIntroMod
		}
	}
	var changes []setupFileChange
	var targetBefore string
	for _, name := range []string{offlineMod, offlineWithIntroMod} {
		path := filepath.Join(data, name)
		before, err := setupFileState(path)
		if err != nil {
			return nil, err
		}
		if before != "" && before != owned[name] {
			return nil, fmt.Errorf("existing file differs from this mod: %s", path)
		}
		if name == target {
			targetBefore = before
		} else if before != "" {
			changes = append(changes, setupRemoval(name, before))
		}
	}
	if !selected {
		if receiptBefore != "" {
			changes = append(changes, setupRemoval(offlineReceiptName, receiptBefore))
		}
		return changes, nil
	}

	content, err := offlinePackage(data, skipIntro)
	if err != nil {
		return nil, err
	}
	pkg := setupBytesChange(target, targetBefore, content)
	if pkg.Before != pkg.After {
		changes = append(changes, pkg)
	}
	receipt := setupBytesChange(offlineReceiptName, receiptBefore, fmt.Appendf(nil, "%s  %s\n", pkg.After, pkg.Name))
	if receipt.Before != receipt.After {
		changes = append(changes, receipt)
	}
	return changes, nil
}

func offlinePackage(data string, skipIntro bool) ([]byte, error) {
	entries, err := readPackage(filepath.Join(data, appPackage), func(id resourceID) bool {
		return id == startupScript || id == updaterScript || id == sharedUIScript
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", appPackage, err)
	}
	if err := patchOfflineScripts(entries); err != nil {
		return nil, err
	}
	if skipIntro {
		entries[startupScript], err = patchSkipIntro(entries[startupScript])
		if err != nil {
			return nil, err
		}
	}
	return writePackage(entries), nil
}

func patchOfflineScripts(entries resources) error {
	const localConfiguration = `b?(b=scrui.ParseJSON(b),simcity.gConfigurationValues.SetConfiguration(b),a&&a()):a?this.InitFromServer(a):this.InitFromServer()`
	const noNetworkConfiguration = `
		var config = {citylog: "", adwebUrl: ""};
		if (b) {
			try {
				var cached = scrui.ParseJSON(b);
				if (cached && typeof cached === "object") config = cached;
			} catch (error) {}
		}
		simcity.gConfigurationValues.SetConfiguration(config);
		if (a) a();
	`
	const switchToSinglePlayer = `scrui.PostGameCommand(scrui.BuildCommand([simcity.kSwitchToSingleplayerAndQuitAndRestart]))`
	const offlineEntry = `if (1 != a[9]) {` + switchToSinglePlayer + `; return; }`
	const localMenuProfile = `
		var profileRequested = false;
		e = function() {
			if (profileRequested) return;
			profileRequested = true;
			var query = scrui.BuildRequestQuery(["UserData"]);
			function requestProfile(retry) {
				scrui.RequestOfflineGameData(query, function(result) {
					var profile = result && result.json;
					if (profile) {
						simcity.gSessionManager.StartSession(profile.screenName, profile, true);
						c.mDataCache.mProfileData = profile;
						c.GoToGameEntryScene();
					} else if (retry) {
						setTimeout(function() { requestProfile(false); }, 250);
					} else {
						gErrorManager.TriggerError(scrui.kErrorCode_HubPreloadingFailed);
					}
				});
			}
			requestProfile(true);
		};
	`
	// Keep local game data on the engine's Single Player path.
	if err := replaceOfflineScript(entries, startupScript, []offlineScriptEdit{
		{"configuration cache", localConfiguration, noNetworkConfiguration},
		{"startup state", `RequestGameData:function(a,b){var c=this;`, `RequestGameData:function(a,b){var c=this;` + offlineEntry},
		{"local menu profile", `b?scrui.RequestGameData([scrui.BuildRequestQuery(["UserData"])],function(a){simcity.gSessionManager.StartSession(a[0].json.screenName,a[0].json,true)}):d?(e=simcity.cLauncher3D.DoLogin,simcity.AddTelemetry("SC_GAME_ENTRY_NOT_AUTHENTICATED",3)):e=function(){c.ShowLogin()};`, localMenuProfile},
		{"offline menu panels", `mStatesToPreload:"SIMCITYWORLD PROFILE OPTIONS HUB_SCENE MY_GAMES LOADING".split(" ")`,
			`mStatesToPreload:"PROFILE OPTIONS HUB_SCENE MY_GAMES LOADING".split(" ")`},
		{"offline panel readiness", `&&simcity.cLauncher3D.mPanels.SIMCITYWORLD_MENU.controller?`, `?`},
		{"disable SimCity World navigation", `GotoSceneState:function(a,` + "\r\n" + `b){`,
			`GotoSceneState:function(a,b){if (a === this.mSceneStates.SIMCITYWORLD) return;`},
		// The local bridge can return an empty slot or fail without calling success.
		// Bound the wait and let the existing handlers process unavailable data.
		{"local preload replies", `scrui.RequestGameData([scrui.BuildRequestQuery(f.datarequest)],function(a){a.length&&(a=a[0]);d(a)})`,
			`scrui.RequestOfflineGameData(scrui.BuildRequestQuery(f.datarequest), function(result) {
				d(result || {});
			})`},
		// Local replies can arrive inside the dispatch call. Finish without
		// relying on a separate timer once each entry has settled.
		{"start local preload", `cLoader.prototype.StartPreload=function(a,b){this.mCompleteCallback=a;this.mErrorCallback=b;this.mPreloadId=(new Date).getTime();this.mToPreload.length=0;for(var c in this.mPreloadEntries)this.mToPreload.push(this.mPreloadEntries[c]);var d=this;this.mCheckTimer=setTimeout(function(){d.Private_CheckFinished()},this.kCheckTimerInterval);for(c in this.mToPreload)this.Private_ExecuteEntry(c)};`,
			`cLoader.prototype.StartPreload=function(complete, fail) {
				this.mCompleteCallback = complete;
				this.mErrorCallback = fail;
				var batch = (this.mPreloadSequence || 0) + 1;
				this.mPreloadSequence = this.mPreloadId = batch;
				var entries = this.mToPreload = this.mPreloadEntries.slice();
				for (var index = 0; index < entries.length && this.mPreloadId === batch; ++index) {
					this.Private_ExecuteEntry(index);
				}
				if (this.mPreloadId === batch) this.Private_CheckFinished();
			};`},
		{"finish local preload on replies", `cLoader.prototype.Private_CheckFinished=function(){this.mCheckTimer=null;for(var a in this.mToPreload)if(null!=this.mToPreload[a]){var b=this;this.mCheckTimer=setTimeout(function(){b.Private_CheckFinished()},this.kCheckTimerInterval);return}this.mToPreload.length=0;"function"==typeof this.mCompleteCallback&&this.mCompleteCallback()};`,
			`cLoader.prototype.Private_CheckFinished=function() {
				if (!this.mPreloadId) return;
				for (var index = 0; index < this.mToPreload.length; ++index) {
					if (this.mToPreload[index] != null) return;
				}
				var complete = this.mCompleteCallback;
				this.mCompleteCallback = null;
				this.mPreloadId = 0;
				this.mToPreload.length = 0;
				if (typeof complete === "function") complete();
			};`},
		// Commit GAME_ENTRY before starting work that can enter HUB_SCENE
		// synchronously from the curtain's preload completion callback.
		{"defer curtain activation until entry scene commits", `cCurtainController.prototype.Activate=function(){this.mUIHandler.Show()};`,
			`cCurtainController.prototype.Activate=function(){};`},
		{"start curtain after entry scene commits", `GoToGameEntryScene:function(){this.ToggleHUD(!1);this.GotoSceneState(this.mSceneStates.GAME_ENTRY)}`,
			`GoToGameEntryScene:function(){
				this.ToggleHUD(false);
				this.GotoSceneState(this.mSceneStates.GAME_ENTRY, function() {
					simcity.gCurtainUIHandler.Show();
				});
			}`},
		{"preloaded profile", `b.mDataCache.mProfileData=a.json;a&&a.json&&(`, `if(a.json)b.mDataCache.mProfileData=a.json;b.mDataCache.mProfileData&&(`},
		{"missing region templates", `a&&(a.json&&a.json.regionTemplates)&&simcity.cLauncher3D.mPanels.MY_GAMES_PANEL.controller.SetRegionTemplates(a.json.regionTemplates)`,
			`simcity.cLauncher3D.mPanels.MY_GAMES_PANEL.controller.SetRegionTemplates((a && a.json && a.json.regionTemplates) || [])`},
		{"preload completion", `if("function"==typeof d.onSuccess)d.onSuccess(a);this.mToPreload[b]=null`,
			`this.mToPreload[b] = null;
			try {
				if (typeof d.onSuccess === "function") d.onSuccess(a);
			} catch (error) {
				gErrorManager.Debug("Single Player preload failed: " + error);
			}
			if (this.mPreloadId === c) this.Private_CheckFinished();`},
		{"profile display after preload", `b.mIsPreloadFinished=!0;simcity.gQuickListUIHandler.ShowProfileData();"function"===typeof a&&a()`,
			`b.mIsPreloadFinished = true;
			try {
				simcity.gQuickListUIHandler.ShowProfileData();
			} finally {
				if (typeof a === "function") a();
			}`},
		{"menu decoration after preload", `b.PostPreLoadCallback();"function"===typeof a&&a()`,
			`try {
				b.PostPreLoadCallback();
			} finally {
				if (typeof a === "function") a();
			}`},
		{"finish menu transition", `cCurtainUIHandler.prototype.HidePreloadingScreen=function(){var a=this;this.HidePreloadingSpinner();setTimeout(function(){a.FadeOut(function(){simcity.cLauncher3D.GoToHubScene()})},1E3)};`,
			`cCurtainUIHandler.prototype.HidePreloadingScreen=function(){
				try {
					this.mPanel.SetVisibility(false);
					simcity.gSessionManager.LoadPage();
				} finally {
					simcity.cLauncher3D.GoToHubScene();
				}
			};`},
		// The hub layout starts with its buttons outside the visible area.
		{"show menu controls", `cHubUIHandler.prototype.Show=function(){var a=this;this.ResetAnimations();this.GetAnimation().Start(scrui.cAnimation.kPlayForward);`,
			`cHubUIHandler.prototype.Show=function(){
				var a = this;
				this.ResetAnimations();
				var animation = this.GetAnimation();
				animation.JumpToTime(animation.GetDurationMS());`},
		{"city loading decoration", `simcity.cLauncher3D.ShowLoadingScreen();simcity.gLoadingScreenUIHandler.SetBoxDate(a)`,
			`simcity.cLauncher3D.ShowLoadingScreen();
			try {
				simcity.gLoadingScreenUIHandler.SetBoxDate(a);
			} catch (error) {
				gErrorManager.Debug("City loading screen decoration failed: " + error);
			}`},
		{"dispatch local city load after preparing its screen", `setTimeout(function(){scrui.PostGameCommand(scrui.BuildCommand(["loadGame",a.id]))},simcity.cMyGamesController.kLoadPause)`,
			`scrui.PostGameCommand(scrui.BuildCommand(["loadGame", a.id]))`},
		{"service messages", `simcity.gSystemMessageController.OpenSystemMessageSocket(this.OpenSystemMessageSocketCallback);`, ""},
		{"network status request", `setTimeout(function(){scrui.PostGameCommand(scrui.BuildCommand([simcity.kRequestNetworkConnectionState]))},` + "\r\n" + `100)`, ""},
		{"network status listener", `simcity.gEventManager.AddEventListener(simcity.gEventTypes.NETWORKCONNECTIONSTATE,0,this.ResetHUB);`, ""},
		{"joinable presence", `simcity.cOriginUtilities.ClearJoinablePresence();`, ""},
		{"offline avatar", `scrui.RequestGameData([scrui.BuildRequestQuery(["origin","CachedUserAvatarPath"])],function(a){a[0]&&(e=scrui.GetFileNameFromPath(a[0]))});if(e)return e`,
			`return simcity.gUIToolbox.kMissingAvatar;`},
		{"offline invite", `simcity.cOriginUtilities.ConsumeInviteString=function(a){var b=[scrui.BuildRequestQuery(["origin","InviteString"])];scrui.RequestGameData(b,function(b){var b=b[0]?b[0]:"",d;0==b.indexOf(simcity.cOriginUtilities.kJoinPrefix)&&(d=["REGION",b.substr(simcity.cOriginUtilities.kJoinPrefix.length)].join());a(d)})};`,
			`simcity.cOriginUtilities.ConsumeInviteString=function(callback){callback()};`},
		{"offline overlay", `simcity.cOriginUtilities.IsIgoEnabled=function(a){var b=[scrui.BuildRequestQuery(["origin","OriginIgoEnabled"])];scrui.RequestGameData(b,function(b){a(b[0]?b[0]:!1)})};`,
			`simcity.cOriginUtilities.IsIgoEnabled=function(callback){callback(false)};`},
		{"promotions", `simcity.gPineController.GetServerPineData();`, ""},
		{"menu advertising panel", `this.Load3dPanel("BILLBOARD");`, ""},
		{"multiplayer buttons", `gUIManager.FindControlByID(this.mControlIds.MULTIPLAYER_BUTTON).SetSelected(!1),`, `this.FindControlByID(this.mControlIds.SIMCITY_WORLD_BUTTON).SetEnabled(false),gUIManager.FindControlByID(this.mControlIds.MULTIPLAYER_BUTTON).SetEnabled(!1),gUIManager.FindControlByID(this.mControlIds.MULTIPLAYER_BUTTON).SetSelected(!1),`},
	}); err != nil {
		return err
	}
	const updaterStart = `simcity.cUpdater.prototype.InitUpdater=function(){`
	const updaterEnd = `simcity.gUpdater.SendData(simcity.kGameMessageUpdaterReady,-1)}`
	const offlineUpdater = updaterStart + `
		var updater = this;
		scrui.RequestGameData([scrui.BuildRequestQuery(["OnlineGameState"])], function(states) {
			if (!states || 1 != states[0]) {
				` + switchToSinglePlayer + `;
				return;
			}
			updater.mOfflineMode = 1;
			updater.mHasInternetConnection = false;
			updater.mDoneStuffAfterInternetConnectionKnown = true;
			updater.HideSPOfflineUIElements();
			updater.SendData(simcity.kGameMessageUpdaterReady, -1);
			updater.SkipUpdate();
		});
	}`
	source := entries[updaterScript]
	start := bytes.Index(source, []byte(updaterStart))
	end := bytes.Index(source, []byte(updaterEnd))
	if start < 0 || end < start || bytes.Count(source, []byte(updaterStart)) != 1 || bytes.Count(source, []byte(updaterEnd)) != 1 {
		return fmt.Errorf("%s: unsupported offline updater startup", appPackage)
	}
	if err := replaceOfflineScript(entries, updaterScript, []offlineScriptEdit{
		{"configuration cache", localConfiguration, noNetworkConfiguration},
		{"updater startup", string(source[start : end+len(updaterEnd)]), offlineUpdater},
		{"updater entry", `!1==this.mOriginOnline&&0==this.mOfflineMode&&this.mHasInternetConnection?this.HandleOriginOffline():this.InitUpdater();`, `this.InitUpdater();`},
		{"updater service messages", `;simcity.gSystemMessageController.OpenSystemMessageSocket(a.OpenSystemMessageSocketCallback)`, ""},
		{"updater promotions", `this.LoadStoreAdsLayout();this.InitErrorManager();this.SetupPine();`, `this.LoadStoreAdsLayout();this.InitErrorManager();`},
		{"updater advertising request", `simcity.cUpdater.prototype.GetAdvertisements=function(a,b){this.Private_GetAdvertisement(a,b)}`,
			`simcity.cUpdater.prototype.GetAdvertisements=function(a,b){this.FindControlByID(b).SetVisibility(false)}`},
	}); err != nil {
		return err
	}
	// Match the optional services by their read-only request path. Native game
	// data and other requests retain their actual result or an offline error.
	const offlineServiceData = `scrui.OfflineServiceData = function(method, url) {
		if (String(method).toLowerCase() !== "get" || typeof url !== "string") return null;
		var path = url.replace(/^(?:https?:)?\/\/[^/?#]*/i, "").split(/[?#]/)[0];
		if (/\/(?:configuration|default_configuration\.json)$/.test(path)) {
			return {configurationValues: {citylog: "", adwebUrl: "", adwebEnabled: false}};
		}
		if (/\/(?:preprod_)?promomessages\.json$/.test(path)) return {promoMessages: {}};
		if (/\/userFeedService\/readFeed$/.test(path)) return {feedResponse: {feed: []}};
		return null;
	};`
	const offlineWebRequests = `
		var offlineError = {code: 0, statusCode: 0, message: "Offline mode", json: {}, url: d};
		if (m) {
			scrui.RequestOfflineGameData(m, function(result) {
				if (result) h(result);
				else if (i) i(offlineError);
			});
			return;
		}
		var body = scrui.OfflineServiceData(g, d);
		setTimeout(function() {
			if (body) {
				h({statusCode: 200, error: null, isJson: true, json: body,
					contentType: "application/json", contentText: JSON.stringify(body), contentXml: null, url: d});
			} else if (i) {
				i(offlineError);
			}
		}, 0);
	`
	const localGameCommands = `scrui.PostGameCommand = function(command, data) {
		if (typeof command === "string" &&
			(command === "requestOnlineState" || command.indexOf("sendtowebsocket/") === 0 ||
			 command.indexOf("originSetJoinableGame/") === 0)) return;
		var manager = scrui.gUIManager.mRequestManager;
		return manager.PostGameCommand(command, data);
	}`
	const externalURL = `scrui.IsExternalOfflineURL = function(url) {
		if (typeof url !== "string") return false;
		var address = url.replace(/^\s+/, "");
		return /^(?:https?:)?\/\//i.test(address) &&
			!/^(?:https?:)?\/\/(?:localhost|127\.0\.0\.1|\[::1\])(?::\d+)?(?:[/?#]|$)/i.test(address);
	};`
	const localXHR = offlineServiceData + externalURL + `scrui.SendXHR=function(a,b){
		if (scrui.IsExternalOfflineURL(a)) {
			b = b || {};
			var body = scrui.OfflineServiceData(b.type || "GET", a);
			var result = body ? (b.dataType === "json" ? body : JSON.stringify(body)) : undefined;
			var complete = function() {
				if (body && typeof b.success === "function") b.success(result);
				else if (!body && typeof b.error === "function") b.error(null, "Offline mode");
			};
			if (b.async === false) {
				complete();
				return result;
			}
			setTimeout(complete, 0);
			return;
		}`
	const localImage = `if (scrui.IsExternalOfflineURL(a)) a = null;`
	const requestOfflineGameData = `
		scrui.RequestOfflineGameData = function(query, callback) {
			var pending = true;
			var timeout = setTimeout(fail, 10000);
			function finish(rows) {
				if (!pending) return;
				pending = false;
				clearTimeout(timeout);
				callback((rows && rows[0]) || null);
			}
			function fail() {
				finish(null);
			}
			try {
				scrui.RequestGameData([query], finish, fail);
			} catch (error) {
				if (!pending) throw error;
				fail();
			}
		};
	`
	return replaceOfflineScript(entries, sharedUIScript, []offlineScriptEdit{
		{"web requests", `0==this.offline||o?scrui.XHR.MakeRequest(c,d,b,g,k,h,i,j,l):m?scrui.RequestGameData([m],function(a){a.length&&(a=a[0]);a?h(a):i()}):console.debug("offline: "+d,a,m,h)`, offlineWebRequests},
		{"local data errors", `scrui.RequestGameData=function(a,b){return scrui.gUIManager.mRequestManager.RequestGameData(a,b)}`,
			`scrui.RequestGameData=function(a,b,c){return scrui.gUIManager.mRequestManager.RequestGameData(a,b,c)};` + requestOfflineGameData},
		{"network commands", `scrui.PostGameCommand=function(a,b){return scrui.gUIManager.mRequestManager.PostGameCommand.call(scrui.gUIManager.mRequestManager,a,b)}`, localGameCommands},
		{"raw web requests", `scrui.SendXHR=function(a,b){`, localXHR},
		{"new images", `scrui.cControlBase.prototype.Private_CreateImageDrawable=function(a){`, `scrui.cControlBase.prototype.Private_CreateImageDrawable=function(a){` + localImage},
		{"updated images", `scrui.cControlBase.prototype.Private_SetImageDrawableFile=function(a){`, `scrui.cControlBase.prototype.Private_SetImageDrawableFile=function(a){` + localImage},
		{"tinted images", `scrui.cWindow.prototype.SetWindowImageTinted=function(a,b,c){`, `scrui.cWindow.prototype.SetWindowImageTinted=function(a,b,c){if (scrui.IsExternalOfflineURL(a)) return;`},
	})
}

type offlineScriptEdit struct {
	context, before, after string
}

func replaceOfflineScript(entries resources, id resourceID, edits []offlineScriptEdit) error {
	source := entries[id]
	for _, edit := range edits {
		if bytes.Count(source, []byte(edit.before)) != 1 {
			return fmt.Errorf("unsupported offline %s in script %08x", edit.context, id.instance)
		}
		source = bytes.Replace(source, []byte(edit.before), []byte(edit.after), 1)
	}
	entries[id] = source
	return nil
}
