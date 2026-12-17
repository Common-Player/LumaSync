package app.lumasync.android;

import com.google.zxing.BarcodeFormat;
import com.google.zxing.EncodeHintType;
import com.google.zxing.common.BitMatrix;
import com.google.zxing.qrcode.QRCodeWriter;
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel;
import java.util.Arrays;
import java.util.Collections;

/** Host-side check of the actual NV21 reader. No Android camera or network needed. */
public final class PairQrTest {
    private static void check(String code, int width, int height, boolean portrait) throws Exception {
        int side = height * 2 / 3;
        BitMatrix qr = new QRCodeWriter().encode(code, BarcodeFormat.QR_CODE, side, side,
            Collections.singletonMap(EncodeHintType.ERROR_CORRECTION, ErrorCorrectionLevel.M));
        byte[] nv21 = new byte[width * height * 3 / 2];
        Arrays.fill(nv21, 0, width * height, (byte) 218);
        for (int y = 0; y < side; ++y) {
            int row = ((height - side) / 2 + y) * width + (width - side) / 2;
            for (int x = 0; x < side; ++x) {
                if (portrait ? qr.get(y, side - 1 - x) : qr.get(x, y)) nv21[row + x] = 28;
            }
        }
        if (!code.equals(PairQr.decode(nv21, width, height))) {
            throw new AssertionError("QR text changed during scan");
        }
    }

    public static void main(String[] args) throws Exception {
        String id = String.join("-", Collections.nCopies(8, "ABCD567"));
        String local = "lumasync://pair?id=" + id + "&addr=tcp%3A%2F%2F192.168.1.12%3A22000";
        String relay = "&addr=relay%3A%2F%2F203.0.113.2%3A22067%2F%3Fid%3D" + id;
        String longId = local + "&v=3" + relay + relay + relay + relay + relay;
        longId += "&padding=" + String.join("", Collections.nCopies(750 - longId.length() - 9, "A"));
        check(id, 1280, 720, true);
        check(local, 1280, 720, false);
        check(longId, 1280, 720, true);
        check(longId, 1920, 1080, false);
        System.out.println("Android QR reader preserves raw IDs and long pairing IDs");
    }
}
