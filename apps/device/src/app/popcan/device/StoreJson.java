package app.popcan.device;

import java.nio.ByteBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.CodingErrorAction;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

final class StoreJson {
    static final int MAX_DEPTH = 16;

    static final class Bad extends Exception {
        Bad(String message) {
            super(message);
        }
    }

    private final String text;
    private int at;

    private StoreJson(String text) {
        this.text = text;
    }

    static Map<String, Object> object(byte[] utf8, int max) throws Bad {
        if (utf8 == null || utf8.length == 0) throw new Bad("empty");
        if (utf8.length > max) throw new Bad("over " + max + " bytes");
        String s;
        try {
            s = StandardCharsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT)
                    .onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(utf8)).toString();
        } catch (CharacterCodingException e) {
            throw new Bad("not UTF-8");
        }
        StoreJson j = new StoreJson(s);
        j.space();
        if (j.peek() != '{') throw new Bad("not an object");
        Map<String, Object> out = j.map(1);
        j.space();
        if (j.at != s.length()) throw new Bad("more after the object");
        return out;
    }

    private Object value(int depth) throws Bad {
        char c = peek();
        switch (c) {
            case '{':
                return map(depth + 1);
            case '[':
                return list(depth + 1);
            case '"':
                return string();
            case 't':
                return word("true", Boolean.TRUE);
            case 'f':
                return word("false", Boolean.FALSE);
            case 'n':
                return word("null", null);
            default:
                return number();
        }
    }

    private Map<String, Object> map(int depth) throws Bad {
        if (depth > MAX_DEPTH) throw new Bad("too deep");
        Map<String, Object> out = new LinkedHashMap<>();
        at++;
        space();
        if (peek() == '}') {
            at++;
            return out;
        }
        while (true) {
            space();
            if (peek() != '"') throw new Bad("no key");
            String key = string();
            space();
            expect(':');
            space();
            if (out.containsKey(key)) throw new Bad("a key twice");
            out.put(key, value(depth));
            space();
            if (peek() == ',') {
                at++;
                continue;
            }
            expect('}');
            return out;
        }
    }

    private List<Object> list(int depth) throws Bad {
        if (depth > MAX_DEPTH) throw new Bad("too deep");
        List<Object> out = new ArrayList<>();
        at++;
        space();
        if (peek() == ']') {
            at++;
            return out;
        }
        while (true) {
            space();
            out.add(value(depth));
            space();
            if (peek() == ',') {
                at++;
                continue;
            }
            expect(']');
            return out;
        }
    }

    private String string() throws Bad {
        StringBuilder b = new StringBuilder();
        at++;
        while (true) {
            char c = peek();
            at++;
            if (c == '"') return b.toString();
            if (c < ' ') throw new Bad("control character in a string");
            if (c != '\\') {
                b.append(c);
                continue;
            }
            c = peek();
            at++;
            switch (c) {
                case '"':
                case '\\':
                case '/':
                    b.append(c);
                    break;
                case 'b':
                    b.append('\b');
                    break;
                case 'f':
                    b.append('\f');
                    break;
                case 'n':
                    b.append('\n');
                    break;
                case 'r':
                    b.append('\r');
                    break;
                case 't':
                    b.append('\t');
                    break;
                case 'u':
                    int code = 0;
                    for (int i = 0; i < 4; i++) {
                        int d = hex(peek());
                        if (d < 0) throw new Bad("bad escape");
                        code = code * 16 + d;
                        at++;
                    }
                    b.append((char) code);
                    break;
                default:
                    throw new Bad("bad escape");
            }
        }
    }

    static int hex(char c) {
        if (c >= '0' && c <= '9') return c - '0';
        if (c >= 'a' && c <= 'f') return c - 'a' + 10;
        if (c >= 'A' && c <= 'F') return c - 'A' + 10;
        return -1;
    }

    private Object number() throws Bad {
        int start = at;
        if (peek() == '-') at++;
        int digits = digits();
        if (digits == 0 || digits > 1 && text.charAt(at - digits) == '0') throw new Bad("bad number");
        boolean whole = true;
        if (at < text.length() && text.charAt(at) == '.') {
            whole = false;
            at++;
            if (digits() == 0) throw new Bad("bad number");
        }
        if (at < text.length() && (text.charAt(at) == 'e' || text.charAt(at) == 'E')) {
            whole = false;
            at++;
            if (at < text.length() && (text.charAt(at) == '+' || text.charAt(at) == '-')) at++;
            if (digits() == 0) throw new Bad("bad number");
        }
        if (at - start > 64) throw new Bad("long number");
        String s = text.substring(start, at);
        try {
            if (whole) return Long.parseLong(s);
        } catch (NumberFormatException e) {
            throw new Bad("number out of range");
        }
        double d = Double.parseDouble(s);
        if (Double.isInfinite(d) || Double.isNaN(d)) throw new Bad("number out of range");
        return d;
    }

    private int digits() {
        int start = at;
        while (at < text.length() && text.charAt(at) >= '0' && text.charAt(at) <= '9') at++;
        return at - start;
    }

    private Object word(String w, Object v) throws Bad {
        if (!text.startsWith(w, at)) throw new Bad("bad word");
        at += w.length();
        return v;
    }

    private void space() {
        while (at < text.length()) {
            char c = text.charAt(at);
            if (c != ' ' && c != '\t' && c != '\n' && c != '\r') return;
            at++;
        }
    }

    private char peek() throws Bad {
        if (at >= text.length()) throw new Bad("cut short");
        return text.charAt(at);
    }

    private void expect(char c) throws Bad {
        if (peek() != c) throw new Bad("no " + c);
        at++;
    }
}
