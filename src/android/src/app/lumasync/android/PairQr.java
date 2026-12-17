package app.lumasync.android;

import com.google.zxing.BinaryBitmap;
import com.google.zxing.DecodeHintType;
import com.google.zxing.PlanarYUVLuminanceSource;
import com.google.zxing.ReaderException;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;
import java.util.Collections;
import java.util.Map;

/** Decode only. The shared pairing form validates the text before any connection attempt. */
final class PairQr {
    private static final Map<DecodeHintType, Boolean> HINTS =
        Collections.singletonMap(DecodeHintType.TRY_HARDER, Boolean.TRUE);

    static String decode(byte[] data, int width, int height) throws ReaderException {
        int n = Math.min(width, height);
        PlanarYUVLuminanceSource frame = new PlanarYUVLuminanceSource(data, width, height,
            (width - n) / 2, (height - n) / 2, n, n, false);
        BinaryBitmap bitmap = new BinaryBitmap(new HybridBinarizer(frame));
        QRCodeReader reader = new QRCodeReader();
        String text;
        try {
            text = reader.decode(bitmap, HINTS).getText();
        } catch (ReaderException firstPass) {
            // Preview rotation doesn't rotate NV21. A dense code can hide its
            // finder patterns from horizontal scans. Retry on the other axis.
            bitmap.getBlackMatrix().rotate90();
            text = reader.decode(bitmap, HINTS).getText();
        }
        return text != null && !text.isEmpty() && text.length() <= 4096 ? text : null;
    }
}
