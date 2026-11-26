// Package groupb holds helpers shared by the group B protocol ports
// (suntech, navis, naviset, atrack, aplicom, meitrack, wialon, progress,
// dualcam, xexun2) that the TrackCore protocol SDK does not provide:
//
//   - PatternBuilder / Parser: Go equivalents of upstream
//     org.traccar.helper.PatternBuilder and org.traccar.helper.Parser
//     (Java regex fragments translated to RE2, Java number parsing
//     semantics, coordinate and date/time formats).
//   - DateBuilder: org.traccar.helper.DateBuilder with java.util.Calendar
//     lenient field semantics.
//   - Java string/number helpers (String.split, Integer.parseInt,
//     Double.parseDouble) whose edge cases decoders depend on.
//
// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.helper.{PatternBuilder,
// Parser,DateBuilder}@45ae7321. Material modifications: number parse
// failures are recorded as a sticky error (Parser.Err) instead of throwing
// NumberFormatException, so decoders reject the frame without panicking;
// "now" is injectable for deterministic tests.
package groupb
