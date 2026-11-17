export namespace core {
	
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
	    coverPath: string;
	    clearCover: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AlbumEditRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tracks = this.convertValues(source["tracks"], AlbumTrackEdit);
	        this.album = source["album"];
	        this.artist = source["artist"];
	        this.coverPath = source["coverPath"];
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
	export class LibraryView {
	    device: DeviceInfo;
	    tracks: core.TrackInfo[];
	    totalMs: number;
	
	    static createFrom(source: any = {}) {
	        return new LibraryView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.device = this.convertValues(source["device"], DeviceInfo);
	        this.tracks = this.convertValues(source["tracks"], core.TrackInfo);
	        this.totalMs = source["totalMs"];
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

}

