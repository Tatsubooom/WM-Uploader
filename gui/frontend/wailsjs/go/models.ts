export namespace core {
	
	export class Identity {
	    gen: number;
	    model: string;
	    source: string;
	    vid: number;
	    pid: number;
	    usb: string;
	
	    static createFrom(source: any = {}) {
	        return new Identity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gen = source["gen"];
	        this.model = source["model"];
	        this.source = source["source"];
	        this.vid = source["vid"];
	        this.pid = source["pid"];
	        this.usb = source["usb"];
	    }
	}
	export class PlaylistInfo {
	    index: number;
	    name: string;
	    tracks: number[];
	    lengthMs: number;
	
	    static createFrom(source: any = {}) {
	        return new PlaylistInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.name = source["name"];
	        this.tracks = source["tracks"];
	        this.lengthMs = source["lengthMs"];
	    }
	}
	export class Profile {
	    gen: number;
	    covers: boolean;
	    aac: boolean;
	    artistMaxCols: number;
	
	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gen = source["gen"];
	        this.covers = source["covers"];
	        this.aac = source["aac"];
	        this.artistMaxCols = source["artistMaxCols"];
	    }
	}
	export class TrackInfo {
	    id: number;
	    title: string;
	    artist: string;
	    album: string;
	    genre: string;
	    trackNo: number;
	    lengthMs: number;
	    codec: string;
	    hasCover: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TrackInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.artist = source["artist"];
	        this.album = source["album"];
	        this.genre = source["genre"];
	        this.trackNo = source["trackNo"];
	        this.lengthMs = source["lengthMs"];
	        this.codec = source["codec"];
	        this.hasCover = source["hasCover"];
	    }
	}

}

export namespace main {
	
	export class AlbumTrackEdit {
	    id: number;
	    title: string;
	
	    static createFrom(source: any = {}) {
	        return new AlbumTrackEdit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	    }
	}
	export class AlbumEditRequest {
	    tracks: AlbumTrackEdit[];
	    album: string;
	    artist: string;
	    coverKey: string;
	    clearCover: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AlbumEditRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tracks = this.convertValues(source["tracks"], AlbumTrackEdit);
	        this.album = source["album"];
	        this.artist = source["artist"];
	        this.coverKey = source["coverKey"];
	        this.clearCover = source["clearCover"];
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
	
	export class CoverImage {
	    url: string;
	    width: number;
	    height: number;
	
	    static createFrom(source: any = {}) {
	        return new CoverImage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.width = source["width"];
	        this.height = source["height"];
	    }
	}
	export class DeviceInfo {
	    drive: string;
	    label: string;
	    serial: string;
	    freeBytes: number;
	    totalBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new DeviceInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.drive = source["drive"];
	        this.label = source["label"];
	        this.serial = source["serial"];
	        this.freeBytes = source["freeBytes"];
	        this.totalBytes = source["totalBytes"];
	    }
	}
	export class DownloadRequest {
	    key: string;
	    url: string;
	    album: string;
	    split: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DownloadRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.url = source["url"];
	        this.album = source["album"];
	        this.split = source["split"];
	    }
	}
	export class GenChoice {
	    gen: number;
	    examples: string;
	    features: string;
	
	    static createFrom(source: any = {}) {
	        return new GenChoice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gen = source["gen"];
	        this.examples = source["examples"];
	        this.features = source["features"];
	    }
	}
	export class LibraryView {
	    device: DeviceInfo;
	    identity: core.Identity;
	    profile: core.Profile;
	    tracks: core.TrackInfo[];
	    totalMs: number;
	    playlists: core.PlaylistInfo[];
	    genError: string;
	    needsGen: boolean;
	    changes: string[];
	
	    static createFrom(source: any = {}) {
	        return new LibraryView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.device = this.convertValues(source["device"], DeviceInfo);
	        this.identity = this.convertValues(source["identity"], core.Identity);
	        this.profile = this.convertValues(source["profile"], core.Profile);
	        this.tracks = this.convertValues(source["tracks"], core.TrackInfo);
	        this.totalMs = source["totalMs"];
	        this.playlists = this.convertValues(source["playlists"], core.PlaylistInfo);
	        this.genError = source["genError"];
	        this.needsGen = source["needsGen"];
	        this.changes = source["changes"];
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
	export class LocalTrack {
	    title: string;
	    durationMs: number;
	    trackNo: number;
	
	    static createFrom(source: any = {}) {
	        return new LocalTrack(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.durationMs = source["durationMs"];
	        this.trackNo = source["trackNo"];
	    }
	}
	export class QueueItem {
	    id: string;
	    path: string;
	    fileName: string;
	    title: string;
	    artist: string;
	    album: string;
	    genre: string;
	    durationMs: number;
	    codec: string;
	    sampleRate: number;
	    convert: boolean;
	    reason: string;
	    mode: string;
	    cover: string;
	    error: string;
	    dir: string;
	    folder: string;
	    fromFolder: boolean;
	    trackNo: number;
	    artistWidth: number;
	    estBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new QueueItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.fileName = source["fileName"];
	        this.title = source["title"];
	        this.artist = source["artist"];
	        this.album = source["album"];
	        this.genre = source["genre"];
	        this.durationMs = source["durationMs"];
	        this.codec = source["codec"];
	        this.sampleRate = source["sampleRate"];
	        this.convert = source["convert"];
	        this.reason = source["reason"];
	        this.mode = source["mode"];
	        this.cover = source["cover"];
	        this.error = source["error"];
	        this.dir = source["dir"];
	        this.folder = source["folder"];
	        this.fromFolder = source["fromFolder"];
	        this.trackNo = source["trackNo"];
	        this.artistWidth = source["artistWidth"];
	        this.estBytes = source["estBytes"];
	    }
	}
	export class ReleaseMatch {
	    release: meta.ReleaseDetail;
	    match: number[];
	    artist: string;
	    artistWidth: number;
	
	    static createFrom(source: any = {}) {
	        return new ReleaseMatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.release = this.convertValues(source["release"], meta.ReleaseDetail);
	        this.match = source["match"];
	        this.artist = source["artist"];
	        this.artistWidth = source["artistWidth"];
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
	export class ReleaseResult {
	    id: string;
	    releaseGroupId: string;
	    title: string;
	    artist: string;
	    date: string;
	    country: string;
	    format: string;
	    type: string;
	    trackCount: number;
	    score: number;
	    thumb: string;
	
	    static createFrom(source: any = {}) {
	        return new ReleaseResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.releaseGroupId = source["releaseGroupId"];
	        this.title = source["title"];
	        this.artist = source["artist"];
	        this.date = source["date"];
	        this.country = source["country"];
	        this.format = source["format"];
	        this.type = source["type"];
	        this.trackCount = source["trackCount"];
	        this.score = source["score"];
	        this.thumb = source["thumb"];
	    }
	}
	export class TransferItem {
	    id: string;
	    coverKey: string;
	    trackNo: number;
	    path: string;
	    title: string;
	    artist: string;
	    album: string;
	    genre: string;
	
	    static createFrom(source: any = {}) {
	        return new TransferItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.coverKey = source["coverKey"];
	        this.trackNo = source["trackNo"];
	        this.path = source["path"];
	        this.title = source["title"];
	        this.artist = source["artist"];
	        this.album = source["album"];
	        this.genre = source["genre"];
	    }
	}
	export class YtDlpStatus {
	    installed: boolean;
	    version: string;
	    path: string;
	    dir: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new YtDlpStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.installed = source["installed"];
	        this.version = source["version"];
	        this.path = source["path"];
	        this.dir = source["dir"];
	        this.error = source["error"];
	    }
	}

}

export namespace meta {
	
	export class Track {
	    disc: number;
	    number: number;
	    title: string;
	    artist: string;
	    lengthMs: number;
	
	    static createFrom(source: any = {}) {
	        return new Track(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.disc = source["disc"];
	        this.number = source["number"];
	        this.title = source["title"];
	        this.artist = source["artist"];
	        this.lengthMs = source["lengthMs"];
	    }
	}
	export class ReleaseDetail {
	    id: string;
	    releaseGroupId: string;
	    title: string;
	    artist: string;
	    date: string;
	    country: string;
	    format: string;
	    type: string;
	    trackCount: number;
	    score: number;
	    genre: string;
	    tracks: Track[];
	
	    static createFrom(source: any = {}) {
	        return new ReleaseDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.releaseGroupId = source["releaseGroupId"];
	        this.title = source["title"];
	        this.artist = source["artist"];
	        this.date = source["date"];
	        this.country = source["country"];
	        this.format = source["format"];
	        this.type = source["type"];
	        this.trackCount = source["trackCount"];
	        this.score = source["score"];
	        this.genre = source["genre"];
	        this.tracks = this.convertValues(source["tracks"], Track);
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

export namespace source {
	
	export class Item {
	    id: string;
	    url: string;
	    title: string;
	    channel: string;
	    duration: number;
	    thumbnail: string;
	    live: boolean;
	    site: string;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new Item(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.url = source["url"];
	        this.title = source["title"];
	        this.channel = source["channel"];
	        this.duration = source["duration"];
	        this.thumbnail = source["thumbnail"];
	        this.live = source["live"];
	        this.site = source["site"];
	        this.count = source["count"];
	    }
	}

}

