export namespace collections {
	
	export class CompilationGame {
	    stopGameId: string;
	    title: string;
	    url: string;
	    posterUrl: string;
	    stopGameScore: string;
	    inLibrary: boolean;
	    duckeGame?: database.GameEntity;
	
	    static createFrom(source: any = {}) {
	        return new CompilationGame(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stopGameId = source["stopGameId"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.posterUrl = source["posterUrl"];
	        this.stopGameScore = source["stopGameScore"];
	        this.inLibrary = source["inLibrary"];
	        this.duckeGame = this.convertValues(source["duckeGame"], database.GameEntity);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CompilationDetail {
	    id: string;
	    title: string;
	    authorName: string;
	    authorAvatar: string;
	    authorUrl: string;
	    gamesCount: number;
	    rating: string;
	    description: string;
	    lastUpdated: string;
	    matchedCount: number;
	    games: CompilationGame[];
	
	    static createFrom(source: any = {}) {
	        return new CompilationDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.authorName = source["authorName"];
	        this.authorAvatar = source["authorAvatar"];
	        this.authorUrl = source["authorUrl"];
	        this.gamesCount = source["gamesCount"];
	        this.rating = source["rating"];
	        this.description = source["description"];
	        this.lastUpdated = source["lastUpdated"];
	        this.matchedCount = source["matchedCount"];
	        this.games = this.convertValues(source["games"], CompilationGame);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class CompilationSummary {
	    id: string;
	    title: string;
	    url: string;
	    authorName: string;
	    authorAvatar: string;
	    authorUrl: string;
	    gamesCount: number;
	    commentsCount: number;
	    rating: string;
	    description: string;
	    previewImages: string[];
	    matchedCount: number;
	
	    static createFrom(source: any = {}) {
	        return new CompilationSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.authorName = source["authorName"];
	        this.authorAvatar = source["authorAvatar"];
	        this.authorUrl = source["authorUrl"];
	        this.gamesCount = source["gamesCount"];
	        this.commentsCount = source["commentsCount"];
	        this.rating = source["rating"];
	        this.description = source["description"];
	        this.previewImages = source["previewImages"];
	        this.matchedCount = source["matchedCount"];
	    }
	}
	export class CompilationsResponse {
	    items: CompilationSummary[];
	    totalPages: number;
	    currentPage: number;
	    sort: string;
	
	    static createFrom(source: any = {}) {
	        return new CompilationsResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], CompilationSummary);
	        this.totalPages = source["totalPages"];
	        this.currentPage = source["currentPage"];
	        this.sort = source["sort"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace community {
	
	export class BannedPeerDTO {
	    peerId: string;
	    nickname: string;
	    avatarHash: string;
	
	    static createFrom(source: any = {}) {
	        return new BannedPeerDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.peerId = source["peerId"];
	        this.nickname = source["nickname"];
	        this.avatarHash = source["avatarHash"];
	    }
	}
	export class CommunityStatus {
	    enabled: boolean;
	    state: string;
	    signalUrl: string;
	    peerId: string;
	    nickname: string;
	    avatarHash: string;
	    turnEnabled: boolean;
	    publicDir: boolean;
	    connectedPeers: number;
	    totalUnread: number;
	    lastError?: string;
	
	    static createFrom(source: any = {}) {
	        return new CommunityStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.state = source["state"];
	        this.signalUrl = source["signalUrl"];
	        this.peerId = source["peerId"];
	        this.nickname = source["nickname"];
	        this.avatarHash = source["avatarHash"];
	        this.turnEnabled = source["turnEnabled"];
	        this.publicDir = source["publicDir"];
	        this.connectedPeers = source["connectedPeers"];
	        this.totalUnread = source["totalUnread"];
	        this.lastError = source["lastError"];
	    }
	}
	export class CreateRoomRequest {
	    title: string;
	    description: string;
	    tags: string[];
	    isPublic: boolean;
	    requiresPassword: boolean;
	    password?: string;
	
	    static createFrom(source: any = {}) {
	        return new CreateRoomRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.description = source["description"];
	        this.tags = source["tags"];
	        this.isPublic = source["isPublic"];
	        this.requiresPassword = source["requiresPassword"];
	        this.password = source["password"];
	    }
	}
	export class CreateShareRequest {
	    roomId: string;
	    localPath: string;
	    title: string;
	    description: string;
	    version: string;
	    tags: string[];
	    steamAppId: number;
	    customCoverPath?: string;
	    postInChat: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CreateShareRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.roomId = source["roomId"];
	        this.localPath = source["localPath"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.version = source["version"];
	        this.tags = source["tags"];
	        this.steamAppId = source["steamAppId"];
	        this.customCoverPath = source["customCoverPath"];
	        this.postInChat = source["postInChat"];
	    }
	}
	export class IndexTaskDTO {
	    taskId: string;
	    roomId: string;
	    title: string;
	    localPath: string;
	    status: string;
	    currentFile: string;
	    processedBytes: number;
	    totalBytes: number;
	    progressPercent: number;
	    speedBps: number;
	    shareId?: string;
	    error?: string;
	    startedAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new IndexTaskDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.taskId = source["taskId"];
	        this.roomId = source["roomId"];
	        this.title = source["title"];
	        this.localPath = source["localPath"];
	        this.status = source["status"];
	        this.currentFile = source["currentFile"];
	        this.processedBytes = source["processedBytes"];
	        this.totalBytes = source["totalBytes"];
	        this.progressPercent = source["progressPercent"];
	        this.speedBps = source["speedBps"];
	        this.shareId = source["shareId"];
	        this.error = source["error"];
	        this.startedAt = source["startedAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class RoomMemberDTO {
	    peerId: string;
	    nickname: string;
	    avatarHash: string;
	    role: string;
	    online: boolean;
	    connType: string;
	    isSelf: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RoomMemberDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.peerId = source["peerId"];
	        this.nickname = source["nickname"];
	        this.avatarHash = source["avatarHash"];
	        this.role = source["role"];
	        this.online = source["online"];
	        this.connType = source["connType"];
	        this.isSelf = source["isSelf"];
	    }
	}
	export class RoomSummaryDTO {
	    roomId: string;
	    rendezvousId: string;
	    signalUrl: string;
	    title: string;
	    description: string;
	    tags: string[];
	    isPublic: boolean;
	    keyEpoch: number;
	    ownerPeerId: string;
	    moderators: string[];
	    bannedPeers: string[];
	    onlineCount: number;
	    unreadCount: number;
	    isOwner: boolean;
	    isModerator: boolean;
	    isMeshLarge: boolean;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new RoomSummaryDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.roomId = source["roomId"];
	        this.rendezvousId = source["rendezvousId"];
	        this.signalUrl = source["signalUrl"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.tags = source["tags"];
	        this.isPublic = source["isPublic"];
	        this.keyEpoch = source["keyEpoch"];
	        this.ownerPeerId = source["ownerPeerId"];
	        this.moderators = source["moderators"];
	        this.bannedPeers = source["bannedPeers"];
	        this.onlineCount = source["onlineCount"];
	        this.unreadCount = source["unreadCount"];
	        this.isOwner = source["isOwner"];
	        this.isModerator = source["isModerator"];
	        this.isMeshLarge = source["isMeshLarge"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class ShareFileEntry {
	    relPath: string;
	    size: number;
	    blake3: string;
	
	    static createFrom(source: any = {}) {
	        return new ShareFileEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.relPath = source["relPath"];
	        this.size = source["size"];
	        this.blake3 = source["blake3"];
	    }
	}
	export class ShareDTO {
	    shareId: string;
	    roomId: string;
	    ownerPeerId: string;
	    ownerNickname: string;
	    manifestHash: string;
	    title: string;
	    description: string;
	    version: string;
	    tags: string[];
	    steamAppId: number;
	    customCoverHash?: string;
	    steamCapsuleUrl?: string;
	    steamHeaderUrl?: string;
	    totalBytes: number;
	    fileCount: number;
	    localPath?: string;
	    isSeeding: boolean;
	    driveOffline?: boolean;
	    isOwner: boolean;
	    onlineSeeders: number;
	    seederPeerIds: string[];
	    files?: ShareFileEntry[];
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new ShareDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.shareId = source["shareId"];
	        this.roomId = source["roomId"];
	        this.ownerPeerId = source["ownerPeerId"];
	        this.ownerNickname = source["ownerNickname"];
	        this.manifestHash = source["manifestHash"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.version = source["version"];
	        this.tags = source["tags"];
	        this.steamAppId = source["steamAppId"];
	        this.customCoverHash = source["customCoverHash"];
	        this.steamCapsuleUrl = source["steamCapsuleUrl"];
	        this.steamHeaderUrl = source["steamHeaderUrl"];
	        this.totalBytes = source["totalBytes"];
	        this.fileCount = source["fileCount"];
	        this.localPath = source["localPath"];
	        this.isSeeding = source["isSeeding"];
	        this.driveOffline = source["driveOffline"];
	        this.isOwner = source["isOwner"];
	        this.onlineSeeders = source["onlineSeeders"];
	        this.seederPeerIds = source["seederPeerIds"];
	        this.files = this.convertValues(source["files"], ShareFileEntry);
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SharedFolderManifest {
	    shareId: string;
	    roomId: string;
	    ownerPeerId: string;
	    ownerPubKey: string;
	    manifestHash: string;
	    title: string;
	    description: string;
	    version: string;
	    tags: string[];
	    steamAppId: number;
	    customCoverHash?: string;
	    totalBytes: number;
	    fileCount: number;
	    pieceSize: number;
	    pieceCount: number;
	    pieceHashes?: string[];
	    files?: ShareFileEntry[];
	    createdAt: number;
	    updatedAt: number;
	    ownerSignature: string;
	
	    static createFrom(source: any = {}) {
	        return new SharedFolderManifest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.shareId = source["shareId"];
	        this.roomId = source["roomId"];
	        this.ownerPeerId = source["ownerPeerId"];
	        this.ownerPubKey = source["ownerPubKey"];
	        this.manifestHash = source["manifestHash"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.version = source["version"];
	        this.tags = source["tags"];
	        this.steamAppId = source["steamAppId"];
	        this.customCoverHash = source["customCoverHash"];
	        this.totalBytes = source["totalBytes"];
	        this.fileCount = source["fileCount"];
	        this.pieceSize = source["pieceSize"];
	        this.pieceCount = source["pieceCount"];
	        this.pieceHashes = source["pieceHashes"];
	        this.files = this.convertValues(source["files"], ShareFileEntry);
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.ownerSignature = source["ownerSignature"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SignalTestResult {
	    ok: boolean;
	    url: string;
	    latencyMs: number;
	    turnEnabled: boolean;
	    publicDir: boolean;
	    version?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new SignalTestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.url = source["url"];
	        this.latencyMs = source["latencyMs"];
	        this.turnEnabled = source["turnEnabled"];
	        this.publicDir = source["publicDir"];
	        this.version = source["version"];
	        this.error = source["error"];
	    }
	}
	export class UpdateShareRequest {
	    shareId: string;
	    roomId: string;
	    title: string;
	    description: string;
	    version: string;
	    tags: string[];
	    steamAppId: number;
	    customCoverPath?: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateShareRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.shareId = source["shareId"];
	        this.roomId = source["roomId"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.version = source["version"];
	        this.tags = source["tags"];
	        this.steamAppId = source["steamAppId"];
	        this.customCoverPath = source["customCoverPath"];
	    }
	}
	export class UploadSessionDTO {
	    sessionKey: string;
	    roomId: string;
	    shareId: string;
	    manifestHash: string;
	    title: string;
	    peerId: string;
	    peerNickname: string;
	    uploadedBytes: number;
	    totalBytes: number;
	    speedBps: number;
	    piecesServed: number;
	    totalPieces: number;
	    active: boolean;
	    lastActiveAt: number;
	
	    static createFrom(source: any = {}) {
	        return new UploadSessionDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionKey = source["sessionKey"];
	        this.roomId = source["roomId"];
	        this.shareId = source["shareId"];
	        this.manifestHash = source["manifestHash"];
	        this.title = source["title"];
	        this.peerId = source["peerId"];
	        this.peerNickname = source["peerNickname"];
	        this.uploadedBytes = source["uploadedBytes"];
	        this.totalBytes = source["totalBytes"];
	        this.speedBps = source["speedBps"];
	        this.piecesServed = source["piecesServed"];
	        this.totalPieces = source["totalPieces"];
	        this.active = source["active"];
	        this.lastActiveAt = source["lastActiveAt"];
	    }
	}

}

export namespace config {
	
	export class CommunitySettings {
	    enabled: boolean;
	    nickname: string;
	    signalingServers: string[];
	    activeSignalingUrl: string;
	    customStunServers: string[];
	    allowTurnFallback: boolean;
	    autoSeedDownloads: boolean;
	    maxUploadKBps: number;
	    maxActiveSeeding: number;
	    catchupHistoryDays: number;
	    muteNotifySound: boolean;
	    muteDesktopNotify: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CommunitySettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.nickname = source["nickname"];
	        this.signalingServers = source["signalingServers"];
	        this.activeSignalingUrl = source["activeSignalingUrl"];
	        this.customStunServers = source["customStunServers"];
	        this.allowTurnFallback = source["allowTurnFallback"];
	        this.autoSeedDownloads = source["autoSeedDownloads"];
	        this.maxUploadKBps = source["maxUploadKBps"];
	        this.maxActiveSeeding = source["maxActiveSeeding"];
	        this.catchupHistoryDays = source["catchupHistoryDays"];
	        this.muteNotifySound = source["muteNotifySound"];
	        this.muteDesktopNotify = source["muteDesktopNotify"];
	    }
	}
	export class TorrentSourceConfig {
	    id: string;
	    name: string;
	    url: string;
	    enabled: boolean;
	    itemCount: number;
	    lastSynced: number;
	    etag?: string;
	    lastModified?: string;
	    lastStatus?: string;
	    lastError?: string;
	    managedByAddon?: string;
	    addonSourceId?: string;
	
	    static createFrom(source: any = {}) {
	        return new TorrentSourceConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.url = source["url"];
	        this.enabled = source["enabled"];
	        this.itemCount = source["itemCount"];
	        this.lastSynced = source["lastSynced"];
	        this.etag = source["etag"];
	        this.lastModified = source["lastModified"];
	        this.lastStatus = source["lastStatus"];
	        this.lastError = source["lastError"];
	        this.managedByAddon = source["managedByAddon"];
	        this.addonSourceId = source["addonSourceId"];
	    }
	}
	export class ServerConfig {
	    id: string;
	    name: string;
	    host: string;
	    port: number;
	    protocol: string;
	    user: string;
	    password?: string;
	    remoteDir: string;
	    isActive: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ServerConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.protocol = source["protocol"];
	        this.user = source["user"];
	        this.password = source["password"];
	        this.remoteDir = source["remoteDir"];
	        this.isActive = source["isActive"];
	    }
	}
	export class AppSettings {
	    downloadPath: string;
	    maxConcurrentFiles: number;
	    maxSpeedKBps: number;
	    theme: string;
	    accentColor: string;
	    steamDeckMode: boolean;
	    steamApiKey: string;
	    enableLogs: boolean;
	    autoExtractArchives: boolean;
	    autoCheckUpdates: boolean;
	    activeServer?: ServerConfig;
	    savedServers: ServerConfig[];
	    torrentSources: TorrentSourceConfig[];
	    torrentAllowedCountries: string[];
	    community: CommunitySettings;
	
	    static createFrom(source: any = {}) {
	        return new AppSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.downloadPath = source["downloadPath"];
	        this.maxConcurrentFiles = source["maxConcurrentFiles"];
	        this.maxSpeedKBps = source["maxSpeedKBps"];
	        this.theme = source["theme"];
	        this.accentColor = source["accentColor"];
	        this.steamDeckMode = source["steamDeckMode"];
	        this.steamApiKey = source["steamApiKey"];
	        this.enableLogs = source["enableLogs"];
	        this.autoExtractArchives = source["autoExtractArchives"];
	        this.autoCheckUpdates = source["autoCheckUpdates"];
	        this.activeServer = this.convertValues(source["activeServer"], ServerConfig);
	        this.savedServers = this.convertValues(source["savedServers"], ServerConfig);
	        this.torrentSources = this.convertValues(source["torrentSources"], TorrentSourceConfig);
	        this.torrentAllowedCountries = source["torrentAllowedCountries"];
	        this.community = this.convertValues(source["community"], CommunitySettings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	

}

export namespace database {
	
	export class CommunityDMConversation {
	    peerId: string;
	    nickname: string;
	    avatarHash: string;
	    lastMessage: string;
	    lastTimestamp: number;
	    lastKind: string;
	    unreadCount: number;
	
	    static createFrom(source: any = {}) {
	        return new CommunityDMConversation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.peerId = source["peerId"];
	        this.nickname = source["nickname"];
	        this.avatarHash = source["avatarHash"];
	        this.lastMessage = source["lastMessage"];
	        this.lastTimestamp = source["lastTimestamp"];
	        this.lastKind = source["lastKind"];
	        this.unreadCount = source["unreadCount"];
	    }
	}
	export class CommunityDMRecord {
	    msgId: string;
	    peerId: string;
	    direction: string;
	    timestamp: number;
	    kind: string;
	    body: string;
	    replyToMsgId?: string;
	    attachmentJson?: string;
	    deliveryStatus: string;
	
	    static createFrom(source: any = {}) {
	        return new CommunityDMRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.msgId = source["msgId"];
	        this.peerId = source["peerId"];
	        this.direction = source["direction"];
	        this.timestamp = source["timestamp"];
	        this.kind = source["kind"];
	        this.body = source["body"];
	        this.replyToMsgId = source["replyToMsgId"];
	        this.attachmentJson = source["attachmentJson"];
	        this.deliveryStatus = source["deliveryStatus"];
	    }
	}
	export class CommunityMessageRecord {
	    msgId: string;
	    roomId: string;
	    senderPeerId: string;
	    keyEpoch: number;
	    lamportClock: number;
	    timestamp: number;
	    kind: string;
	    body: string;
	    replyToMsgId?: string;
	    attachmentJson?: string;
	    createdAt: number;
	
	    static createFrom(source: any = {}) {
	        return new CommunityMessageRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.msgId = source["msgId"];
	        this.roomId = source["roomId"];
	        this.senderPeerId = source["senderPeerId"];
	        this.keyEpoch = source["keyEpoch"];
	        this.lamportClock = source["lamportClock"];
	        this.timestamp = source["timestamp"];
	        this.kind = source["kind"];
	        this.body = source["body"];
	        this.replyToMsgId = source["replyToMsgId"];
	        this.attachmentJson = source["attachmentJson"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class DownloadRecord {
	    id: string;
	    gameId: number;
	    gameTitle: string;
	    remotePath: string;
	    localPath: string;
	    totalBytes: number;
	    downloadedBytes: number;
	    status: string;
	    errorMessage: string;
	    isTorrent: boolean;
	    magnetUri?: string;
	    isDdl: boolean;
	    ddlHost?: string;
	    currentPart?: number;
	    totalParts?: number;
	    isP2p: boolean;
	    communityRoomId?: string;
	    communityShareId?: string;
	    communityManifestHash?: string;
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new DownloadRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.gameId = source["gameId"];
	        this.gameTitle = source["gameTitle"];
	        this.remotePath = source["remotePath"];
	        this.localPath = source["localPath"];
	        this.totalBytes = source["totalBytes"];
	        this.downloadedBytes = source["downloadedBytes"];
	        this.status = source["status"];
	        this.errorMessage = source["errorMessage"];
	        this.isTorrent = source["isTorrent"];
	        this.magnetUri = source["magnetUri"];
	        this.isDdl = source["isDdl"];
	        this.ddlHost = source["ddlHost"];
	        this.currentPart = source["currentPart"];
	        this.totalParts = source["totalParts"];
	        this.isP2p = source["isP2p"];
	        this.communityRoomId = source["communityRoomId"];
	        this.communityShareId = source["communityShareId"];
	        this.communityManifestHash = source["communityManifestHash"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class GameVariant {
	    id: number;
	    rawName: string;
	    cleanTitle: string;
	    sizeBytes: number;
	    sizeDisplay: string;
	    sourceType: string;
	    torrentSource?: string;
	    remotePath?: string;
	    magnetUri?: string;
	    uris?: string[];
	    hosters?: string[];
	    uploadDate?: string;
	    createdAt?: string;
	    updatedAt?: string;
	    isDirectory: boolean;
	    steamAppId?: number;
	
	    static createFrom(source: any = {}) {
	        return new GameVariant(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.rawName = source["rawName"];
	        this.cleanTitle = source["cleanTitle"];
	        this.sizeBytes = source["sizeBytes"];
	        this.sizeDisplay = source["sizeDisplay"];
	        this.sourceType = source["sourceType"];
	        this.torrentSource = source["torrentSource"];
	        this.remotePath = source["remotePath"];
	        this.magnetUri = source["magnetUri"];
	        this.uris = source["uris"];
	        this.hosters = source["hosters"];
	        this.uploadDate = source["uploadDate"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.isDirectory = source["isDirectory"];
	        this.steamAppId = source["steamAppId"];
	    }
	}
	export class SteamMovie {
	    id: number;
	    name: string;
	    thumbnail: string;
	    mp4?: string;
	    webm?: string;
	    hls?: string;
	
	    static createFrom(source: any = {}) {
	        return new SteamMovie(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.thumbnail = source["thumbnail"];
	        this.mp4 = source["mp4"];
	        this.webm = source["webm"];
	        this.hls = source["hls"];
	    }
	}
	export class GameEntity {
	    id: number;
	    rawName: string;
	    cleanTitle: string;
	    searchTitle: string;
	    canonicalKey?: string;
	    remotePath: string;
	    sizeBytes: number;
	    sizeDisplay: string;
	    isDirectory: boolean;
	    isCollection: boolean;
	    parentPath: string;
	    steamAppId: number;
	    steamSynced: boolean;
	    steamTitle?: string;
	    shortDescription?: string;
	    detailedDescription?: string;
	    headerImage?: string;
	    capsuleImage?: string;
	    backgroundImage?: string;
	    iconUrl?: string;
	    screenshots?: string[];
	    movies?: SteamMovie[];
	    genres?: string[];
	    tags?: string[];
	    developers?: string[];
	    publishers?: string[];
	    releaseDate?: string;
	    controllerSupport?: string;
	    pcRequirements?: string;
	    metacriticScore?: number;
	    reviewScoreDesc?: string;
	    reviewPercent?: number;
	    totalReviews?: number;
	    sourceType?: string;
	    torrentSource?: string;
	    magnetUri?: string;
	    uris?: string[];
	    hosters?: string[];
	    uploadDate?: string;
	    createdAt?: string;
	    updatedAt?: string;
	    favoriteStatus?: string;
	    variants?: GameVariant[];
	
	    static createFrom(source: any = {}) {
	        return new GameEntity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.rawName = source["rawName"];
	        this.cleanTitle = source["cleanTitle"];
	        this.searchTitle = source["searchTitle"];
	        this.canonicalKey = source["canonicalKey"];
	        this.remotePath = source["remotePath"];
	        this.sizeBytes = source["sizeBytes"];
	        this.sizeDisplay = source["sizeDisplay"];
	        this.isDirectory = source["isDirectory"];
	        this.isCollection = source["isCollection"];
	        this.parentPath = source["parentPath"];
	        this.steamAppId = source["steamAppId"];
	        this.steamSynced = source["steamSynced"];
	        this.steamTitle = source["steamTitle"];
	        this.shortDescription = source["shortDescription"];
	        this.detailedDescription = source["detailedDescription"];
	        this.headerImage = source["headerImage"];
	        this.capsuleImage = source["capsuleImage"];
	        this.backgroundImage = source["backgroundImage"];
	        this.iconUrl = source["iconUrl"];
	        this.screenshots = source["screenshots"];
	        this.movies = this.convertValues(source["movies"], SteamMovie);
	        this.genres = source["genres"];
	        this.tags = source["tags"];
	        this.developers = source["developers"];
	        this.publishers = source["publishers"];
	        this.releaseDate = source["releaseDate"];
	        this.controllerSupport = source["controllerSupport"];
	        this.pcRequirements = source["pcRequirements"];
	        this.metacriticScore = source["metacriticScore"];
	        this.reviewScoreDesc = source["reviewScoreDesc"];
	        this.reviewPercent = source["reviewPercent"];
	        this.totalReviews = source["totalReviews"];
	        this.sourceType = source["sourceType"];
	        this.torrentSource = source["torrentSource"];
	        this.magnetUri = source["magnetUri"];
	        this.uris = source["uris"];
	        this.hosters = source["hosters"];
	        this.uploadDate = source["uploadDate"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.favoriteStatus = source["favoriteStatus"];
	        this.variants = this.convertValues(source["variants"], GameVariant);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FavoriteItem {
	    gameId: number;
	    status: string;
	    addedAt: string;
	    updatedAt: string;
	    customExePath: string;
	    launchArguments: string;
	    game: GameEntity;
	
	    static createFrom(source: any = {}) {
	        return new FavoriteItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.status = source["status"];
	        this.addedAt = source["addedAt"];
	        this.updatedAt = source["updatedAt"];
	        this.customExePath = source["customExePath"];
	        this.launchArguments = source["launchArguments"];
	        this.game = this.convertValues(source["game"], GameEntity);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class MetadataDBStats {
	    totalGames: number;
	    syncedGames: number;
	    matchedSteam: number;
	    matchedSgdb: number;
	    unmatchedGames: number;
	    pendingGames: number;
	    cachedMetadata: number;
	    missingIcons: number;
	
	    static createFrom(source: any = {}) {
	        return new MetadataDBStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.totalGames = source["totalGames"];
	        this.syncedGames = source["syncedGames"];
	        this.matchedSteam = source["matchedSteam"];
	        this.matchedSgdb = source["matchedSgdb"];
	        this.unmatchedGames = source["unmatchedGames"];
	        this.pendingGames = source["pendingGames"];
	        this.cachedMetadata = source["cachedMetadata"];
	        this.missingIcons = source["missingIcons"];
	    }
	}
	export class MetadataExportResult {
	    cancelled: boolean;
	    filePath: string;
	    metadataCount: number;
	    mappingCount: number;
	    fileSizeBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new MetadataExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cancelled = source["cancelled"];
	        this.filePath = source["filePath"];
	        this.metadataCount = source["metadataCount"];
	        this.mappingCount = source["mappingCount"];
	        this.fileSizeBytes = source["fileSizeBytes"];
	    }
	}
	export class MetadataImportResult {
	    cancelled: boolean;
	    filePath: string;
	    metadataCount: number;
	    linkedGames: number;
	
	    static createFrom(source: any = {}) {
	        return new MetadataImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cancelled = source["cancelled"];
	        this.filePath = source["filePath"];
	        this.metadataCount = source["metadataCount"];
	        this.linkedGames = source["linkedGames"];
	    }
	}

}

export namespace downloader {
	
	export class DownloadProgressEvent {
	    downloadId: string;
	    gameId: number;
	    gameTitle: string;
	    coverImage?: string;
	    downloadedBytes: number;
	    totalBytes: number;
	    progressPercent: number;
	    speedBytesPerSec: number;
	    speedDisplay: string;
	    etaSeconds: number;
	    etaDisplay: string;
	    status: string;
	    currentFile: string;
	    fileIndex: number;
	    totalFiles: number;
	    localPath: string;
	    errorMessage?: string;
	    isTorrent: boolean;
	    magnetUri?: string;
	    torrentSeeds: number;
	    torrentPeers: number;
	    isDdl: boolean;
	    ddlHost?: string;
	    currentPart?: number;
	    totalParts?: number;
	    isP2p: boolean;
	    communityRoomId?: string;
	    communityShareId?: string;
	    communityManifestHash?: string;
	    p2pSeeds: number;
	    p2pPeers: number;
	
	    static createFrom(source: any = {}) {
	        return new DownloadProgressEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.downloadId = source["downloadId"];
	        this.gameId = source["gameId"];
	        this.gameTitle = source["gameTitle"];
	        this.coverImage = source["coverImage"];
	        this.downloadedBytes = source["downloadedBytes"];
	        this.totalBytes = source["totalBytes"];
	        this.progressPercent = source["progressPercent"];
	        this.speedBytesPerSec = source["speedBytesPerSec"];
	        this.speedDisplay = source["speedDisplay"];
	        this.etaSeconds = source["etaSeconds"];
	        this.etaDisplay = source["etaDisplay"];
	        this.status = source["status"];
	        this.currentFile = source["currentFile"];
	        this.fileIndex = source["fileIndex"];
	        this.totalFiles = source["totalFiles"];
	        this.localPath = source["localPath"];
	        this.errorMessage = source["errorMessage"];
	        this.isTorrent = source["isTorrent"];
	        this.magnetUri = source["magnetUri"];
	        this.torrentSeeds = source["torrentSeeds"];
	        this.torrentPeers = source["torrentPeers"];
	        this.isDdl = source["isDdl"];
	        this.ddlHost = source["ddlHost"];
	        this.currentPart = source["currentPart"];
	        this.totalParts = source["totalParts"];
	        this.isP2p = source["isP2p"];
	        this.communityRoomId = source["communityRoomId"];
	        this.communityShareId = source["communityShareId"];
	        this.communityManifestHash = source["communityManifestHash"];
	        this.p2pSeeds = source["p2pSeeds"];
	        this.p2pPeers = source["p2pPeers"];
	    }
	}
	export class StorageDriveInfo {
	    id: string;
	    label: string;
	    path: string;
	    type: string;
	    freeBytes: number;
	    totalBytes: number;
	    usedBytes: number;
	    duckeBytes: number;
	    freeGB: string;
	    totalGB: string;
	    usedGB: string;
	    duckeGB: string;
	    isDefault: boolean;
	
	    static createFrom(source: any = {}) {
	        return new StorageDriveInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.path = source["path"];
	        this.type = source["type"];
	        this.freeBytes = source["freeBytes"];
	        this.totalBytes = source["totalBytes"];
	        this.usedBytes = source["usedBytes"];
	        this.duckeBytes = source["duckeBytes"];
	        this.freeGB = source["freeGB"];
	        this.totalGB = source["totalGB"];
	        this.usedGB = source["usedGB"];
	        this.duckeGB = source["duckeGB"];
	        this.isDefault = source["isDefault"];
	    }
	}
	export class TorrentSeedQuery {
	    id: number;
	    magnetUri: string;
	
	    static createFrom(source: any = {}) {
	        return new TorrentSeedQuery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.magnetUri = source["magnetUri"];
	    }
	}

}

export namespace geoip {
	
	export class CountryInfo {
	    code: string;
	    nameRu: string;
	    nameEn: string;
	    popular: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CountryInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.nameRu = source["nameRu"];
	        this.nameEn = source["nameEn"];
	        this.popular = source["popular"];
	    }
	}
	export class StatusInfo {
	    loaded: boolean;
	    ipv4Ranges: number;
	    ipv6Ranges: number;
	    countryCount: number;
	    updatedAt: number;
	    source: string;
	    isCustomUpdated: boolean;
	    isActive: boolean;
	    allowedCountries: string[];
	    blockedCount: number;
	    allowedCount: number;
	
	    static createFrom(source: any = {}) {
	        return new StatusInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.loaded = source["loaded"];
	        this.ipv4Ranges = source["ipv4Ranges"];
	        this.ipv6Ranges = source["ipv6Ranges"];
	        this.countryCount = source["countryCount"];
	        this.updatedAt = source["updatedAt"];
	        this.source = source["source"];
	        this.isCustomUpdated = source["isCustomUpdated"];
	        this.isActive = source["isActive"];
	        this.allowedCountries = source["allowedCountries"];
	        this.blockedCount = source["blockedCount"];
	        this.allowedCount = source["allowedCount"];
	    }
	}

}

export namespace logger {
	
	export class LogEntry {
	    id: number;
	    timestamp: string;
	    level: string;
	    source: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new LogEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.timestamp = source["timestamp"];
	        this.level = source["level"];
	        this.source = source["source"];
	        this.message = source["message"];
	    }
	}

}

export namespace main {
	
	export class AppInfo {
	    name: string;
	    version: string;
	
	    static createFrom(source: any = {}) {
	        return new AppInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.version = source["version"];
	    }
	}
	export class ConnectionTestResult {
	    success: boolean;
	    protocolUsed: string;
	    errorMessage: string;
	    cleanedHost?: string;
	    cleanedDir?: string;
	    cleanedPort?: number;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionTestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.success = source["success"];
	        this.protocolUsed = source["protocolUsed"];
	        this.errorMessage = source["errorMessage"];
	        this.cleanedHost = source["cleanedHost"];
	        this.cleanedDir = source["cleanedDir"];
	        this.cleanedPort = source["cleanedPort"];
	    }
	}
	export class DiskSpaceInfo {
	    freeBytes: number;
	    totalBytes: number;
	    freeGB: string;
	    totalGB: string;
	
	    static createFrom(source: any = {}) {
	        return new DiskSpaceInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.freeBytes = source["freeBytes"];
	        this.totalBytes = source["totalBytes"];
	        this.freeGB = source["freeGB"];
	        this.totalGB = source["totalGB"];
	    }
	}
	export class FavoriteLaunchConfig {
	    exePath: string;
	    launchArgs: string;
	
	    static createFrom(source: any = {}) {
	        return new FavoriteLaunchConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.exePath = source["exePath"];
	        this.launchArgs = source["launchArgs"];
	    }
	}
	export class GamePageDetails {
	    game: database.GameEntity;
	    downloadStatus: string;
	    downloadProgress?: downloader.DownloadProgressEvent;
	    localPath?: string;
	    isInstalled: boolean;
	    logoUrl?: string;
	    bannerUrl?: string;
	    coverUrl?: string;
	    backgroundUrl?: string;
	
	    static createFrom(source: any = {}) {
	        return new GamePageDetails(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.game = this.convertValues(source["game"], database.GameEntity);
	        this.downloadStatus = source["downloadStatus"];
	        this.downloadProgress = this.convertValues(source["downloadProgress"], downloader.DownloadProgressEvent);
	        this.localPath = source["localPath"];
	        this.isInstalled = source["isInstalled"];
	        this.logoUrl = source["logoUrl"];
	        this.bannerUrl = source["bannerUrl"];
	        this.coverUrl = source["coverUrl"];
	        this.backgroundUrl = source["backgroundUrl"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SourceSyncItemReport {
	    sourceId: string;
	    sourceName: string;
	    status: string;
	    processed: number;
	    added: number;
	    updated: number;
	    unchanged: number;
	    removed: number;
	    conflict: number;
	    error?: string;
	    durationMs: number;
	
	    static createFrom(source: any = {}) {
	        return new SourceSyncItemReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourceId = source["sourceId"];
	        this.sourceName = source["sourceName"];
	        this.status = source["status"];
	        this.processed = source["processed"];
	        this.added = source["added"];
	        this.updated = source["updated"];
	        this.unchanged = source["unchanged"];
	        this.removed = source["removed"];
	        this.conflict = source["conflict"];
	        this.error = source["error"];
	        this.durationMs = source["durationMs"];
	    }
	}
	export class SourceSyncReport {
	    totalSources: number;
	    succeeded: number;
	    notModified: number;
	    failed: number;
	    dataChanged: boolean;
	    items: SourceSyncItemReport[];
	
	    static createFrom(source: any = {}) {
	        return new SourceSyncReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.totalSources = source["totalSources"];
	        this.succeeded = source["succeeded"];
	        this.notModified = source["notModified"];
	        this.failed = source["failed"];
	        this.dataChanged = source["dataChanged"];
	        this.items = this.convertValues(source["items"], SourceSyncItemReport);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SteamSearchResult {
	    id: number;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new SteamSearchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	    }
	}

}

export namespace metadata {
	
	export class MetadataRecentItem {
	    gameId: number;
	    title: string;
	    appId: number;
	    status: string;
	    message?: string;
	    timestamp: number;
	
	    static createFrom(source: any = {}) {
	        return new MetadataRecentItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gameId = source["gameId"];
	        this.title = source["title"];
	        this.appId = source["appId"];
	        this.status = source["status"];
	        this.message = source["message"];
	        this.timestamp = source["timestamp"];
	    }
	}
	export class MetadataProgress {
	    isSyncing: boolean;
	    isPaused: boolean;
	    current: number;
	    total: number;
	    currentGame: string;
	    speedPerMin: number;
	    etaSeconds: number;
	
	    static createFrom(source: any = {}) {
	        return new MetadataProgress(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.isSyncing = source["isSyncing"];
	        this.isPaused = source["isPaused"];
	        this.current = source["current"];
	        this.total = source["total"];
	        this.currentGame = source["currentGame"];
	        this.speedPerMin = source["speedPerMin"];
	        this.etaSeconds = source["etaSeconds"];
	    }
	}
	export class MetadataDetailedStatus {
	    progress: MetadataProgress;
	    stats: database.MetadataDBStats;
	    isRunning: boolean;
	    isPaused: boolean;
	    cooldownSeconds: number;
	    backoffCount: number;
	    sessionProcessed: number;
	    sessionMatched: number;
	    sessionSgdb: number;
	    sessionNotFound: number;
	    sessionErrors: number;
	    startedAt: number;
	    recentItems: MetadataRecentItem[];
	
	    static createFrom(source: any = {}) {
	        return new MetadataDetailedStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.progress = this.convertValues(source["progress"], MetadataProgress);
	        this.stats = this.convertValues(source["stats"], database.MetadataDBStats);
	        this.isRunning = source["isRunning"];
	        this.isPaused = source["isPaused"];
	        this.cooldownSeconds = source["cooldownSeconds"];
	        this.backoffCount = source["backoffCount"];
	        this.sessionProcessed = source["sessionProcessed"];
	        this.sessionMatched = source["sessionMatched"];
	        this.sessionSgdb = source["sessionSgdb"];
	        this.sessionNotFound = source["sessionNotFound"];
	        this.sessionErrors = source["sessionErrors"];
	        this.startedAt = source["startedAt"];
	        this.recentItems = this.convertValues(source["recentItems"], MetadataRecentItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class SteamAnonymizedReview {
	    id: string;
	    votedUp: boolean;
	    review: string;
	    playtimeHours: string;
	    playtimeAtReview?: string;
	    votesUp: number;
	    votesFunny: number;
	    timestampCreated: number;
	    language: string;
	
	    static createFrom(source: any = {}) {
	        return new SteamAnonymizedReview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.votedUp = source["votedUp"];
	        this.review = source["review"];
	        this.playtimeHours = source["playtimeHours"];
	        this.playtimeAtReview = source["playtimeAtReview"];
	        this.votesUp = source["votesUp"];
	        this.votesFunny = source["votesFunny"];
	        this.timestampCreated = source["timestampCreated"];
	        this.language = source["language"];
	    }
	}
	export class SteamCandidate {
	    appId: number;
	    name: string;
	    tinyImage: string;
	    score: number;
	
	    static createFrom(source: any = {}) {
	        return new SteamCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appId = source["appId"];
	        this.name = source["name"];
	        this.tinyImage = source["tinyImage"];
	        this.score = source["score"];
	    }
	}
	export class SteamReviewsResponse {
	    reviews: SteamAnonymizedReview[];
	    cursor: string;
	    totalReviews: number;
	    hasMore: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SteamReviewsResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.reviews = this.convertValues(source["reviews"], SteamAnonymizedReview);
	        this.cursor = source["cursor"];
	        this.totalReviews = source["totalReviews"];
	        this.hasMore = source["hasMore"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace scrapers {
	
	export class SourceView {
	    id: string;
	    name: string;
	    description?: string;
	    outputFile: string;
	    supportsUpdate: boolean;
	    supportsFull: boolean;
	    enabled: boolean;
	    settingsSchema?: SettingField[];
	    settings?: Record<string, any>;
	    lastRun: number;
	    lastMode?: string;
	    lastStatus?: string;
	    lastError?: string;
	    lastItemCount: number;
	    lastDurationMs: number;
	
	    static createFrom(source: any = {}) {
	        return new SourceView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.outputFile = source["outputFile"];
	        this.supportsUpdate = source["supportsUpdate"];
	        this.supportsFull = source["supportsFull"];
	        this.enabled = source["enabled"];
	        this.settingsSchema = this.convertValues(source["settingsSchema"], SettingField);
	        this.settings = source["settings"];
	        this.lastRun = source["lastRun"];
	        this.lastMode = source["lastMode"];
	        this.lastStatus = source["lastStatus"];
	        this.lastError = source["lastError"];
	        this.lastItemCount = source["lastItemCount"];
	        this.lastDurationMs = source["lastDurationMs"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SelectOption {
	    value: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new SelectOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.value = source["value"];
	        this.label = source["label"];
	    }
	}
	export class SettingField {
	    key: string;
	    label: string;
	    description?: string;
	    type: string;
	    default?: any;
	    placeholder?: string;
	    required?: boolean;
	    min?: number;
	    max?: number;
	    options?: SelectOption[];
	
	    static createFrom(source: any = {}) {
	        return new SettingField(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.description = source["description"];
	        this.type = source["type"];
	        this.default = source["default"];
	        this.placeholder = source["placeholder"];
	        this.required = source["required"];
	        this.min = source["min"];
	        this.max = source["max"];
	        this.options = this.convertValues(source["options"], SelectOption);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AddonView {
	    id: string;
	    name: string;
	    version: string;
	    author?: string;
	    description?: string;
	    homepage?: string;
	    dir: string;
	    isLinked: boolean;
	    runtimeType: string;
	    runtimeAvailable: boolean;
	    runtimeError?: string;
	    enabled: boolean;
	    scheduleMode: string;
	    scheduleHours: number;
	    settingsSchema?: SettingField[];
	    settings?: Record<string, any>;
	    sources: SourceView[];
	
	    static createFrom(source: any = {}) {
	        return new AddonView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.version = source["version"];
	        this.author = source["author"];
	        this.description = source["description"];
	        this.homepage = source["homepage"];
	        this.dir = source["dir"];
	        this.isLinked = source["isLinked"];
	        this.runtimeType = source["runtimeType"];
	        this.runtimeAvailable = source["runtimeAvailable"];
	        this.runtimeError = source["runtimeError"];
	        this.enabled = source["enabled"];
	        this.scheduleMode = source["scheduleMode"];
	        this.scheduleHours = source["scheduleHours"];
	        this.settingsSchema = this.convertValues(source["settingsSchema"], SettingField);
	        this.settings = source["settings"];
	        this.sources = this.convertValues(source["sources"], SourceView);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConfigUpdate {
	    addonId: string;
	    scheduleMode: string;
	    scheduleHours: number;
	    addonSettings?: Record<string, any>;
	    sourceSettings?: Record<string, any>;
	    sourceEnabled?: Record<string, boolean>;
	
	    static createFrom(source: any = {}) {
	        return new ConfigUpdate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.addonId = source["addonId"];
	        this.scheduleMode = source["scheduleMode"];
	        this.scheduleHours = source["scheduleHours"];
	        this.addonSettings = source["addonSettings"];
	        this.sourceSettings = source["sourceSettings"];
	        this.sourceEnabled = source["sourceEnabled"];
	    }
	}
	export class LogLine {
	    timestamp: number;
	    addonId: string;
	    sourceId: string;
	    stream: string;
	    level: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new LogLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.timestamp = source["timestamp"];
	        this.addonId = source["addonId"];
	        this.sourceId = source["sourceId"];
	        this.stream = source["stream"];
	        this.level = source["level"];
	        this.message = source["message"];
	    }
	}
	export class RunProgressEvent {
	    active: boolean;
	    addonId?: string;
	    addonName?: string;
	    sourceId?: string;
	    sourceName?: string;
	    mode?: string;
	    stage?: string;
	    current: number;
	    total: number;
	    message?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new RunProgressEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.active = source["active"];
	        this.addonId = source["addonId"];
	        this.addonName = source["addonName"];
	        this.sourceId = source["sourceId"];
	        this.sourceName = source["sourceName"];
	        this.mode = source["mode"];
	        this.stage = source["stage"];
	        this.current = source["current"];
	        this.total = source["total"];
	        this.message = source["message"];
	        this.error = source["error"];
	    }
	}
	
	

}

export namespace signalproto {
	
	export class PublicRoomCard {
	    roomId: string;
	    rendezvousId: string;
	    ownerPubKey: string;
	    title: string;
	    description: string;
	    tags: string[];
	    requiresPassword: boolean;
	    onlineCount?: number;
	    updatedAt: number;
	    signature: string;
	
	    static createFrom(source: any = {}) {
	        return new PublicRoomCard(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.roomId = source["roomId"];
	        this.rendezvousId = source["rendezvousId"];
	        this.ownerPubKey = source["ownerPubKey"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.tags = source["tags"];
	        this.requiresPassword = source["requiresPassword"];
	        this.onlineCount = source["onlineCount"];
	        this.updatedAt = source["updatedAt"];
	        this.signature = source["signature"];
	    }
	}

}

export namespace steam {
	
	export class SteamExportResult {
	    appid: number;
	    appname: string;
	    steamRunning: boolean;
	    shortcutsVdf: string;
	    gridDir: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new SteamExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appid = source["appid"];
	        this.appname = source["appname"];
	        this.steamRunning = source["steamRunning"];
	        this.shortcutsVdf = source["shortcutsVdf"];
	        this.gridDir = source["gridDir"];
	        this.message = source["message"];
	    }
	}

}

export namespace updater {
	
	export class UpdateInfo {
	    currentVersion: string;
	    latestVersion: string;
	    hasUpdate: boolean;
	    releaseNotes: string;
	    releaseName: string;
	    // Go type: time
	    releaseDate: any;
	    releaseUrl: string;
	    downloadUrl: string;
	    assetName: string;
	    assetSize: number;
	    assetMissing?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.currentVersion = source["currentVersion"];
	        this.latestVersion = source["latestVersion"];
	        this.hasUpdate = source["hasUpdate"];
	        this.releaseNotes = source["releaseNotes"];
	        this.releaseName = source["releaseName"];
	        this.releaseDate = this.convertValues(source["releaseDate"], null);
	        this.releaseUrl = source["releaseUrl"];
	        this.downloadUrl = source["downloadUrl"];
	        this.assetName = source["assetName"];
	        this.assetSize = source["assetSize"];
	        this.assetMissing = source["assetMissing"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UpdateStatus {
	    state: string;
	    errorMessage?: string;
	    updateInfo?: UpdateInfo;
	
	    static createFrom(source: any = {}) {
	        return new UpdateStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.errorMessage = source["errorMessage"];
	        this.updateInfo = this.convertValues(source["updateInfo"], UpdateInfo);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

