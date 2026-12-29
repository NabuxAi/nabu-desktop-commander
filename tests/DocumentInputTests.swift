import Foundation

@main enum DocumentInputTests {
    static func main() {
        for path in ["file:///Users/demo/Essay.docx", "file:///private/tmp/no-extension",
                     "file:///Volumes/editor/report.rtf", "https://editor.example/test",
                     "file:///Users/demo/متن.txt".addingPercentEncoding(withAllowedCharacters:.urlFragmentAllowed)!] {
            precondition(DocumentInput.documentURL(path), path)
        }
        for bad in [nil, "", "file:///", "relative.docx", "mailto:user@example.org", "javascript:ignored", "https://"] {
            precondition(!DocumentInput.documentURL(bad))
        }
        for name in ["local.demo.Editor","com.example.spreadsheet","com.apple.TextEdit","local.نابو"] {
            precondition(DocumentInput.supportsApp(name))
        }
        for name in ["", "com.apple.Terminal", "com.apple.Passwords", "com.apple.loginwindow",
                     "com.apple.systempreferences", "com.nabuxai.commander.mac"] {
            precondition(!DocumentInput.supportsApp(name))
        }
        for role in ["AXTextArea","AXTextField","AXWebArea","AXComboBox"] {
            for editable in [false,true] {
                for secure in [false,true] {
                    for subrole in ["","AXSecureTextField","AXSearchField"] {
                        let expected = editable && !secure && subrole.isEmpty
                        precondition(DocumentInput.allowsEditor(role:role,subrole:subrole,protected:secure,
                            settable:editable,location:20000000,length:130000) == expected)
                    }
                }
            }
        }
        precondition(!DocumentInput.allowsEditor(role:"AXButton",subrole:"",protected:false,settable:true,location:0,length:0))
        precondition(!DocumentInput.allowsEditor(role:"AXTextArea",subrole:"",protected:false,settable:true,location:-1,length:0))
        print("Document roles, eligibility, protected fields and large selections passed")
    }
}
