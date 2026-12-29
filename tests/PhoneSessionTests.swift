import Foundation

@main enum PhoneSessionTests {
    static func main() throws {
        var state = PhoneSession()
        let first = state.generation
        precondition(!state.connected && state.receivedHeartbeat(first))
        state.invalidate()
        precondition(!state.receivedHeartbeat(first) && !state.connected)
        let next = state.generation
        precondition(state.receivedHeartbeat(next))
        let yes = try PhoneSession.linked(Data(#"{"linked":true,"online":false}"#.utf8))
        let no = try PhoneSession.linked(Data(#"{"linked":false,"online":true}"#.utf8))
        precondition(yes && !no)
        precondition((try? PhoneSession.linked(Data(#"{"linked":"true"}"#.utf8))) == nil)
        func request(_ action:String, inner:String = "phone", outer:String = "phone",
                     op:String = "mobile_action", id:String = "aabbccddeeff001122334455") -> MobileCommand? {
            PhoneSession.command(MobileJob(id:id, device_id:outer, operation:op,
                path:"{\"device_id\":\"\(inner)\",\"action\":\"\(action)\"}"),device:"phone")
        }
        for name in ["speak","status","shortcut_run","file_share","file_info","open_url"] {
            precondition(request(name)?.action == name)
        }
        precondition(request("exec") == nil)
        precondition(request("status",inner:"someone-else") == nil)
        precondition(request("status",outer:"someone-else") == nil)
        precondition(request("status",op:"exec") == nil)
        precondition(request("status",id:"../bad") == nil)
        print("Phone session, link and command checks passed")
    }
}
