export namespace main {
	
	export class AppState {
	    hasConfig: boolean;
	    account: string;
	    lastIP: string;
	    autoStartEnabled: boolean;
	    autoStartInstalled: boolean;
	    status: string;
	    statusMessage: string;
	    portalMessage: string;
	    configPath: string;
	    lastCheckedAt: string;
	    networkCooldownUntil: string;
	    isBusy: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AppState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hasConfig = source["hasConfig"];
	        this.account = source["account"];
	        this.lastIP = source["lastIP"];
	        this.autoStartEnabled = source["autoStartEnabled"];
	        this.autoStartInstalled = source["autoStartInstalled"];
	        this.status = source["status"];
	        this.statusMessage = source["statusMessage"];
	        this.portalMessage = source["portalMessage"];
	        this.configPath = source["configPath"];
	        this.lastCheckedAt = source["lastCheckedAt"];
	        this.networkCooldownUntil = source["networkCooldownUntil"];
	        this.isBusy = source["isBusy"];
	    }
	}

}

