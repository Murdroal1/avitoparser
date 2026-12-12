export namespace main {
	
	export class SettingsData {
	    telegramToken: string;
	    telegramChat: number;
	    dealRatio: number;
	    minSamples: number;
	    intervalMinutes: number;
	    autoScan: boolean;
	    baselineHours: number;
	    scanPages: number;
	    regions: string[];
	    priceMax: number;
	    minPrice: number;
	    delaySec: number;
	
	    static createFrom(source: any = {}) {
	        return new SettingsData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.telegramToken = source["telegramToken"];
	        this.telegramChat = source["telegramChat"];
	        this.dealRatio = source["dealRatio"];
	        this.minSamples = source["minSamples"];
	        this.intervalMinutes = source["intervalMinutes"];
	        this.autoScan = source["autoScan"];
	        this.baselineHours = source["baselineHours"];
	        this.scanPages = source["scanPages"];
	        this.regions = source["regions"];
	        this.priceMax = source["priceMax"];
	        this.minPrice = source["minPrice"];
	        this.delaySec = source["delaySec"];
	    }
	}
	export class ThemeData {
	    font: string;
	    accent: string;
	    accent2: string;
	    background: string;
	    effects: boolean;
	    density: string;
	    radius: number;
	    scale: number;
	
	    static createFrom(source: any = {}) {
	        return new ThemeData(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.font = source["font"];
	        this.accent = source["accent"];
	        this.accent2 = source["accent2"];
	        this.background = source["background"];
	        this.effects = source["effects"];
	        this.density = source["density"];
	        this.radius = source["radius"];
	        this.scale = source["scale"];
	    }
	}

}

export namespace service {
	
	export class AvitoSession {
	    loggedIn: boolean;
	    name: string;
	    checkedAt: string;
	    checking: boolean;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new AvitoSession(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.loggedIn = source["loggedIn"];
	        this.name = source["name"];
	        this.checkedAt = source["checkedAt"];
	        this.checking = source["checking"];
	        this.error = source["error"];
	    }
	}
	export class LinkInfo {
	    ok: boolean;
	    url: string;
	    region: string;
	    regionName: string;
	    query: string;
	    isItem: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new LinkInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.url = source["url"];
	        this.region = source["region"];
	        this.regionName = source["regionName"];
	        this.query = source["query"];
	        this.isItem = source["isItem"];
	        this.message = source["message"];
	    }
	}
	export class Offer {
	    id: string;
	    title: string;
	    price: number;
	    model: string;
	    median: number;
	    floor: number;
	    saving: number;
	    discount: number;
	    url: string;
	    location: string;
	    verified: boolean;
	    riskScore: number;
	    riskNotes: string[];
	
	    static createFrom(source: any = {}) {
	        return new Offer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.price = source["price"];
	        this.model = source["model"];
	        this.median = source["median"];
	        this.floor = source["floor"];
	        this.saving = source["saving"];
	        this.discount = source["discount"];
	        this.url = source["url"];
	        this.location = source["location"];
	        this.verified = source["verified"];
	        this.riskScore = source["riskScore"];
	        this.riskNotes = source["riskNotes"];
	    }
	}
	export class OfferDetails {
	    id: string;
	    title: string;
	    price: number;
	    model: string;
	    low: number;
	    median: number;
	    high: number;
	    floor: number;
	    saving: number;
	    discount: number;
	    url: string;
	    location: string;
	    seller: string;
	    description: string;
	    descError?: string;
	    verdict: string;
	    riskScore: number;
	    valueScore: number;
	    riskNotes: string[];
	
	    static createFrom(source: any = {}) {
	        return new OfferDetails(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.price = source["price"];
	        this.model = source["model"];
	        this.low = source["low"];
	        this.median = source["median"];
	        this.high = source["high"];
	        this.floor = source["floor"];
	        this.saving = source["saving"];
	        this.discount = source["discount"];
	        this.url = source["url"];
	        this.location = source["location"];
	        this.seller = source["seller"];
	        this.description = source["description"];
	        this.descError = source["descError"];
	        this.verdict = source["verdict"];
	        this.riskScore = source["riskScore"];
	        this.valueScore = source["valueScore"];
	        this.riskNotes = source["riskNotes"];
	    }
	}
	export class RangeRow {
	    model: string;
	    low: number;
	    median: number;
	    high: number;
	    floor: number;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new RangeRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = source["model"];
	        this.low = source["low"];
	        this.median = source["median"];
	        this.high = source["high"];
	        this.floor = source["floor"];
	        this.count = source["count"];
	    }
	}
	export class Region {
	    slug: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new Region(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.slug = source["slug"];
	        this.name = source["name"];
	    }
	}
	export class Setup {
	    link: string;
	    region: string;
	    regionName: string;
	    onboarded: boolean;
	    installed: boolean;
	    hasData: boolean;
	    autostart: boolean;
	    configPath: string;
	    defaultLink: string;
	    telegramChat: number;
	    telegramSet: boolean;
	    scanRunning: boolean;
	    products: number;
	    defaultProduct: string;
	
	    static createFrom(source: any = {}) {
	        return new Setup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.link = source["link"];
	        this.region = source["region"];
	        this.regionName = source["regionName"];
	        this.onboarded = source["onboarded"];
	        this.installed = source["installed"];
	        this.hasData = source["hasData"];
	        this.autostart = source["autostart"];
	        this.configPath = source["configPath"];
	        this.defaultLink = source["defaultLink"];
	        this.telegramChat = source["telegramChat"];
	        this.telegramSet = source["telegramSet"];
	        this.scanRunning = source["scanRunning"];
	        this.products = source["products"];
	        this.defaultProduct = source["defaultProduct"];
	    }
	}
	export class Status {
	    scanning: boolean;
	    siteTotal: number;
	    fetched: number;
	    gopro: number;
	    working: number;
	    skipped: number;
	    unknown: number;
	    models: number;
	    deals: number;
	    seen: number;
	    watch: number;
	    lastScan: number;
	    lastScanAgo: string;
	    lastAttempt: number;
	    lastAttemptAgo: string;
	    lastErr: string;
	    telegramConfigured: boolean;
	    statePath: string;
	    autoScan: boolean;
	    nextScanIn: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.scanning = source["scanning"];
	        this.siteTotal = source["siteTotal"];
	        this.fetched = source["fetched"];
	        this.gopro = source["gopro"];
	        this.working = source["working"];
	        this.skipped = source["skipped"];
	        this.unknown = source["unknown"];
	        this.models = source["models"];
	        this.deals = source["deals"];
	        this.seen = source["seen"];
	        this.watch = source["watch"];
	        this.lastScan = source["lastScan"];
	        this.lastScanAgo = source["lastScanAgo"];
	        this.lastAttempt = source["lastAttempt"];
	        this.lastAttemptAgo = source["lastAttemptAgo"];
	        this.lastErr = source["lastErr"];
	        this.telegramConfigured = source["telegramConfigured"];
	        this.statePath = source["statePath"];
	        this.autoScan = source["autoScan"];
	        this.nextScanIn = source["nextScanIn"];
	    }
	}

}

