import java.io.OutputStream;
import java.security.MessageDigest;
import java.security.cert.X509Certificate;
import java.util.HexFormat;
import java.util.jar.JarFile;

// Read every payload entry so the JDK verifies its signature before we inspect the signer.
class VerifyPlayBundle {
    public static void main(String[] args) throws Exception {
        int count = 0;
        try (var jar = new JarFile(args[0], true)) {
            var files = jar.entries();
            while (files.hasMoreElements()) {
                var entry = files.nextElement();
                if (entry.isDirectory() || entry.getName().startsWith("META-INF/")) continue;
                try (var input = jar.getInputStream(entry)) {
                    input.transferTo(OutputStream.nullOutputStream());
                }
                var signers = entry.getCodeSigners();
                if (signers == null || signers.length != 1)
                    throw new SecurityException("Expected one signer per payload entry");
                var cert = (X509Certificate) signers[0].getSignerCertPath().getCertificates().get(0);
                cert.checkValidity();
                var sha = MessageDigest.getInstance("SHA-256").digest(cert.getEncoded());
                if (!HexFormat.of().formatHex(sha).equals(args[1])
                        || cert.getSubjectX500Principal().getName().contains("CN=Android Debug"))
                    throw new SecurityException("Unexpected or debug upload certificate");
                count++;
            }
        }
        if (count == 0) throw new SecurityException("No signed payload");
        System.out.println("Checked the upload certificate on " + count + " entries.");
    }
}
