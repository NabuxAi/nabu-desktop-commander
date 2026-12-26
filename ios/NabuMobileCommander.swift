import SwiftUI
import UIKit
import Security
import CryptoKit
import AVFoundation
import UniformTypeIdentifiers

struct MobileJob: Decodable, Identifiable {
    let id: String
    let device_id: String
    let operation: String
    let path: String
}
struct MobileCommand: Decodable {
    let device_id: String
    let action: String
    let target: String?
}
struct MobileCredentials: Codable {
    let id: String
    let token: String
    static func fresh() throws -> Self {
        func hex(_ n: Int) throws -> String {
            var bytes = [UInt8](repeating: 0,count:n)
            let code = bytes.withUnsafeMutableBytes { SecRandomCopyBytes(kSecRandomDefault,n,$0.baseAddress!) }
            guard code == errSecSuccess else { throw MobileError.invalid }
            return bytes.map { String(format:"%02x",$0) }.joined()
        }
        return try Self(id:hex(12),token:hex(32))
    }
    static let query: [String:Any] = [kSecClass as String:kSecClassGenericPassword,kSecAttrService as String:"com.nabuxai.commander.ios",kSecAttrAccount as String:"device"]
    static func load() -> Self? {
        var q=query
        q[kSecReturnData as String]=true
        q[kSecMatchLimit as String]=kSecMatchLimitOne
        var result:CFTypeRef?
        guard SecItemCopyMatching(q as CFDictionary,&result)==errSecSuccess,let data=result as? Data else{return nil}
        return try? JSONDecoder().decode(Self.self,from:data)
    }
    func save() throws {
        let data=try JSONEncoder().encode(self)
        var q=Self.query
        q[kSecValueData as String]=data
        q[kSecAttrAccessible as String]=kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        let status=SecItemAdd(q as CFDictionary,nil)
        guard status==errSecSuccess else {throw MobileError.invalid}
    }
}
enum MobileError: Error { case invalid, unavailable }
final class NoRedirect: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session:URLSession,task:URLSessionTask,willPerformHTTPRedirection response:HTTPURLResponse,newRequest request:URLRequest,completionHandler:@escaping (URLRequest?)->Void){completionHandler(nil)}
}
@MainActor final class MobileModel:ObservableObject {
    @Published var status="Not connected"
    @Published var shortcuts=UserDefaults.standard.string(forKey:"allowed.shortcuts") ?? ""
    @Published var pending:MobileJob?
    @Published var busy=false
    @Published var enabled=false
    @Published var choosingFile=false
    @Published var confirmingShare=false
    @Published var shareDescription=""
    private var shareURL:URL?
    private var fileJob:MobileJob?
    private let speech=AVSpeechSynthesizer()
    private var deadline=Date.distantPast
    private var credentials=MobileCredentials.load()
    private let root="https://link.nabuxai.com"
    private let session=URLSession(configuration:.ephemeral,delegate:NoRedirect(),delegateQueue:nil)
    private var allowed:Set<String> {Set((UserDefaults.standard.string(forKey:"allowed.shortcuts") ?? "").split(separator:"\n").map{$0.trimmingCharacters(in:.whitespacesAndNewlines)}.filter{ !$0.isEmpty })}
    func saveAllowlist(){UserDefaults.standard.set(shortcuts,forKey:"allowed.shortcuts")}
    private func call(_ path:String,_ body:[String:Any]?=nil) async throws -> Data {
        guard let c=credentials,let url=URL(string:root+path) else{throw MobileError.invalid}
        var r=URLRequest(url:url);r.httpMethod="POST";r.timeoutInterval=28
        r.setValue(c.id,forHTTPHeaderField:"X-Device-ID");r.setValue("Bearer "+c.token,forHTTPHeaderField:"Authorization");r.setValue("application/json",forHTTPHeaderField:"Content-Type")
        if let body {r.httpBody=try JSONSerialization.data(withJSONObject:body)}
        let (data,response)=try await session.data(for:r)
        guard let http=response as? HTTPURLResponse,(200..<300).contains(http.statusCode) else{throw MobileError.unavailable}
        return data
    }
    func link() async {
        guard !busy else{return};busy=true;defer{busy=false}
        do{
            if credentials==nil {let c=try MobileCredentials.fresh();try c.save();credentials=c}
            let data=try await call("/v1/agent/register",["name":UIDevice.current.model])
            guard let reply=try JSONSerialization.jsonObject(with:data) as? [String:Any] else{throw MobileError.invalid}
            if reply["linked"] as? Bool == true{status="Linked; enable request checks";return}
            guard let verify=reply["verify"] as? String,verify.range(of:"^[a-f0-9]{64}$",options:.regularExpression) != nil,let url=URL(string:root+"/connect#verify="+verify) else{throw MobileError.invalid}
            status="Complete verification in browser"
            _=await UIApplication.shared.open(url)
        }catch{status="Link unavailable"}
    }
    func poll() async {
        guard !busy,enabled,pending==nil,fileJob==nil,UIApplication.shared.applicationState == .active else{return}
        busy=true;defer{busy=false}
        do{
            let linked=try await call("/v1/agent/link-status")
            guard let state=try JSONSerialization.jsonObject(with:linked) as? [String:Any],state["linked"] as? Bool == true else{throw MobileError.invalid}
            let capabilities=["mobile:status","mobile:open_url","mobile:speak","mobile:file_info","mobile:file_share"]+(allowed.isEmpty ? []:["mobile:shortcut_run"])
            _=try await call("/v1/agent/heartbeat",["host":UIDevice.current.model,"os":"ios","arch":"arm64","desktop_actions":capabilities])
            let data=try await call("/v1/agent/poll")
            if data.isEmpty || ["null",""].contains(String(data:data,encoding:.utf8)?.trimmingCharacters(in:.whitespacesAndNewlines) ?? ""){status="Gateway reachable — no request";return}
            let job=try JSONDecoder().decode(MobileJob.self,from:data)
            guard job.device_id==credentials?.id,job.operation=="mobile_action" else{throw MobileError.invalid}
            guard enabled,UIApplication.shared.applicationState == .active else{await report(job,false,"Session no longer active");return}
            pending=job;deadline=Date().addingTimeInterval(30);status="Review request"
        }catch{status="Not connected or request unavailable"}
    }
    func disconnect() {
        enabled=false;status="Disconnected"
        let job=pending ?? fileJob
        pending=nil;fileJob=nil;choosingFile=false;confirmingShare=false;shareURL=nil
        speech.stopSpeaking(at:.immediate)
        Task {
            if let job {await report(job,false,"Denied locally")}
            _=try? await call("/v1/agent/disconnect")
            if !enabled {status="Disconnected"}
        }
    }
    func backgrounded() {
        Task { _=try? await call("/v1/agent/disconnect") }
    }
    func expireApproval() async {
        if Date()>=deadline,let job=pending {pending=nil;await report(job,false,"Approval expired")}
    }
    func selectFile(_ result:Result<URL,Error>) async {
        guard let job=fileJob else{return}
        guard enabled,Date()<deadline,case .success(let url)=result else{fileJob=nil;await report(job,false,"File selection cancelled or expired");return}
        let scoped=url.startAccessingSecurityScopedResource()
        defer {if scoped {url.stopAccessingSecurityScopedResource()}}
        do {
            let info=try url.resourceValues(forKeys:[.nameKey,.fileSizeKey,.contentTypeKey])
            let cleanName=String(String.UnicodeScalarView(Array((info.name ?? "Selected document").unicodeScalars.filter{!CharacterSet.controlCharacters.contains($0) && $0.value != 47 && $0.value != 92}.prefix(60))))
            let summary:[String:Any]=["name":cleanName.isEmpty ? "Document":cleanName,"size_bytes":info.fileSize ?? -1,"type":info.contentType?.identifier ?? "unknown"]
            if let cmd=try? JSONDecoder().decode(MobileCommand.self,from:Data(job.path.utf8)),cmd.action=="file_share"{
                guard (info.fileSize ?? 0)<=524288 else{fileJob=nil;await report(job,false,"File exceeds 512 KiB");return}
                shareURL=url;shareDescription="\(cleanName) — \(info.fileSize ?? -1) bytes (if known). Temporary share for 10 minutes, downloadable by your linked account."
                confirmingShare=true
                return
            }
            fileJob=nil
            let data=try JSONSerialization.data(withJSONObject:summary)
            await report(job,true,String(decoding:data,as:UTF8.self))
        }catch{fileJob=nil;await report(job,false,"File metadata unavailable")}
    }
    func confirmShare(_ approve:Bool) async {
        guard let job=fileJob else{return}
        let url=shareURL
        fileJob=nil;shareURL=nil;confirmingShare=false
        guard approve,enabled,Date()<deadline,UIApplication.shared.applicationState == .active,let url else{await report(job,false,"File sharing denied or expired");return}
        let scoped=url.startAccessingSecurityScopedResource()
        defer {if scoped {url.stopAccessingSecurityScopedResource()}}
        do{
            let info=try url.resourceValues(forKeys:[.nameKey,.contentTypeKey,.isRegularFileKey])
            guard info.isRegularFile==true else{throw MobileError.invalid}
            let file=try FileHandle(forReadingFrom:url)
            defer{try? file.close()}
            let bytes=try file.read(upToCount:524289) ?? Data()
            guard bytes.count<=524288 else{throw MobileError.invalid}
            let name=String(String.UnicodeScalarView(Array((info.name ?? "Document").unicodeScalars.filter{!CharacterSet.controlCharacters.contains($0) && $0.value != 47 && $0.value != 92}.prefix(60))))
            let summary:[String:Any]=["name":name.isEmpty ? "Document":name,"size_bytes":bytes.count,"type":info.contentType?.identifier ?? "unknown"]
            let detail=String(decoding:try JSONSerialization.data(withJSONObject:summary),as:UTF8.self)
            await report(job,true,detail,bytes:bytes)
        }catch{await report(job,false,"Unable to share selected file")}
    }
    func review(_ approve:Bool) async {
        guard let job=pending else{return};pending=nil
        guard approve,enabled,Date()<deadline,UIApplication.shared.applicationState == .active else{await report(job,false,"Denied or expired locally");return}
        do{
            let cmd=try JSONDecoder().decode(MobileCommand.self,from:Data(job.path.utf8))
            guard cmd.device_id==credentials?.id else{throw MobileError.invalid}
            let target=cmd.target ?? ""
            switch cmd.action {
            case "speak":
                guard !target.isEmpty,target.utf8.count<=1024 else{throw MobileError.invalid}
                speech.speak(AVSpeechUtterance(string:target))
                await report(job,true,"Speech queued on device; playback completion not verified")
            case "file_info","file_share":
                fileJob=job;choosingFile=true
            case "status":
                await report(job,true,"iOS "+UIDevice.current.systemVersion)
            case "open_url":
                guard let parts=URLComponents(string:target),["https","http"].contains(parts.scheme ?? ""),parts.host != nil,parts.user==nil,let url=parts.url else{throw MobileError.invalid}
                let ok=await UIApplication.shared.open(url)
                await report(job,ok,ok ? "URL open accepted; page outcome not verified":"URL open rejected")
            case "shortcut_run":
                guard allowed.contains(target) else{throw MobileError.invalid}
                var u=URLComponents();u.scheme="shortcuts";u.host="run-shortcut";u.queryItems=[URLQueryItem(name:"name",value:target)]
                guard let url=u.url else{throw MobileError.invalid}
                let ok=await UIApplication.shared.open(url)
                await report(job,ok,ok ? "Shortcut launch requested; completion not verified":"Shortcut unavailable")
            default:throw MobileError.invalid
            }
        }catch{await report(job,false,"Unsupported or denied action")}
    }
    private func report(_ job:MobileJob,_ ok:Bool,_ detail:String,bytes:Data?=nil)async {
        do{
            var result:[String:Any]=["exit_code":ok ? 0:1,"stdout":ok ? detail:"","error":ok ? "":detail]
            if let bytes,ok {result["data_base64"]=bytes.base64EncodedString();result["sha256"]=SHA256.hash(data:bytes).map{String(format:"%02x",$0)}.joined()}
            _=try await call("/v1/agent/result/"+job.id,result);status=detail
        }
        catch{status="Result delivery unavailable; do not repeat automatically"}
    }
}
@main struct NabuMobileCommanderApp: App {
    @StateObject private var model=MobileModel()
    @Environment(\.scenePhase) private var scenePhase
    var body:some Scene {
        WindowGroup {
            NavigationStack {
                Form {
                    Section { NavigationLink("Nabu Pilot · نقاشی و فرمان صوتی") { PilotView().navigationTitle("Nabu Pilot").navigationBarTitleDisplayMode(.inline) } }
                    Section("Connection"){
                        Text(model.status)
                        Button("Link via NabuAuth"){Task{await model.link()}}.disabled(model.busy)
                        Toggle("Allow foreground requests",isOn:Binding(get:{model.enabled},set:{value in if value {model.enabled=true} else {model.disconnect()} }))
                        Button("Check requests"){Task{await model.poll()}}.disabled(!model.enabled||model.busy||model.pending != nil)
                        Button("Disconnect",role:.destructive){model.disconnect()}
                    }
                    Section("Locally approved Shortcuts"){
                        TextEditor(text:$model.shortcuts).frame(minHeight:100)
                        Button("Save names"){model.saveAllowlist()}
                        Text("One exact Shortcut name per line. The phone must approve each request. No arbitrary screen control.").font(.footnote)
                    }
                    if let job=model.pending{
                        Section("Review request"){
                            Text(job.path).textSelection(.enabled)
                            Button("Approve"){Task{await model.review(true)}}
                            Button("Deny",role:.destructive){Task{await model.review(false)}}
                        }
                    }
                }.navigationTitle("Nabu Commander")
                .fileImporter(isPresented:$model.choosingFile,allowedContentTypes:[.item]) { result in Task {await model.selectFile(result)} }
                .alert("Share selected file?",isPresented:$model.confirmingShare){Button("Cancel",role:.cancel){Task{await model.confirmShare(false)}};Button("Share"){Task{await model.confirmShare(true)}}} message:{Text(model.shareDescription)}
                .task { while !Task.isCancelled { if scenePhase == .active {await model.expireApproval();await model.poll()};try? await Task.sleep(nanoseconds:2_000_000_000) } }
                .onChange(of:scenePhase) { phase in if phase == .background {model.backgrounded()} }
            }
        }
    }
}
