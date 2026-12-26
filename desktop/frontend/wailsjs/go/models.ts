export namespace main {
	
	export class Dashboard {
	    appName: string;
	    version: string;
	    network: string;
	    nodeStatus: string;
	    walletStatus: string;
	    dataDirectory: string;
	    databasePath: string;
	    chainStatus: string;
	    balance: string;
	    blockHeight: number;
	    blockCount: number;
	    tipHash: string;
	    totalIssued: string;
	    utxoCount: number;
	    lastError: string;
	
	    static createFrom(source: any = {}) {
	        return new Dashboard(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appName = source["appName"];
	        this.version = source["version"];
	        this.network = source["network"];
	        this.nodeStatus = source["nodeStatus"];
	        this.walletStatus = source["walletStatus"];
	        this.dataDirectory = source["dataDirectory"];
	        this.databasePath = source["databasePath"];
	        this.chainStatus = source["chainStatus"];
	        this.balance = source["balance"];
	        this.blockHeight = source["blockHeight"];
	        this.blockCount = source["blockCount"];
	        this.tipHash = source["tipHash"];
	        this.totalIssued = source["totalIssued"];
	        this.utxoCount = source["utxoCount"];
	        this.lastError = source["lastError"];
	    }
	}

}

