//go:build ios && cgo

#import <AVFoundation/AVFoundation.h>
#import <Speech/Speech.h>
#import <UIKit/UIKit.h>
#include <stdint.h>

extern void cvSpeechResult(uint64_t, char *, int, char *);

#if __has_feature(objc_arc)
#define CV_AUTORELEASE(x) (x)
#else
#define CV_AUTORELEASE(x) [(x) autorelease]
#endif

// All session ownership and callbacks are serialized on the main queue. The audio
// tap only writes to the request retained by its block.
@interface CVSpeechSession : NSObject
@property(nonatomic) uint64_t token;
@property(nonatomic,strong) SFSpeechRecognizer *recognizer;
@property(nonatomic,strong) SFSpeechRecognitionTask *task;
@property(nonatomic,strong) SFSpeechAudioBufferRecognitionRequest *request;
@property(nonatomic,strong) AVAudioEngine *engine;
@property(nonatomic) BOOL tapped;
@property(nonatomic) BOOL audioActive;
- (void)begin:(uint64_t)token;
- (void)finish:(uint64_t)token;
- (void)complete:(NSString *)text error:(NSString *)error;
- (void)reset;
@end

static CVSpeechSession *session(void) {
    static CVSpeechSession *shared;
    static dispatch_once_t once;
    dispatch_once(&once, ^{ shared = [[CVSpeechSession alloc] init]; });
    return shared;
}

@implementation CVSpeechSession
- (instancetype)init {
    if ((self = [super init])) {
        NSNotificationCenter *center = NSNotificationCenter.defaultCenter;
        [center addObserver:self selector:@selector(background:) name:UIApplicationDidEnterBackgroundNotification object:nil];
        [center addObserver:self selector:@selector(interrupted:) name:AVAudioSessionInterruptionNotification object:nil];
    }
    return self;
}
- (void)background:(NSNotification *)note {
    if (self.token) [self complete:nil error:@"录音已停止，打开应用后可继续编辑草稿"];
}
- (void)interrupted:(NSNotification *)note {
    if ([note.userInfo[AVAudioSessionInterruptionTypeKey] unsignedIntegerValue] != AVAudioSessionInterruptionTypeBegan) return;
    dispatch_async(dispatch_get_main_queue(), ^{
        if (self.token) [self complete:nil error:@"麦克风已被其他音频会话中断"];
    });
}
- (void)endCapture {
    if (self.tapped) {
        [self.engine.inputNode removeTapOnBus:0];
        self.tapped = NO;
    }
    [self.engine stop];
    [self.request endAudio];
    if (self.audioActive) {
        [AVAudioSession.sharedInstance setActive:NO withOptions:AVAudioSessionSetActiveOptionNotifyOthersOnDeactivation error:nil];
        self.audioActive = NO;
    }
}
- (void)reset {
    self.token = 0;
    [self endCapture];
    [self.task cancel];
    self.task = nil;
    self.request = nil;
    self.engine = nil;
    self.recognizer = nil;
}
- (void)complete:(NSString *)text error:(NSString *)error {
    uint64_t token = self.token;
    if (!token) return;
    [self reset];
    cvSpeechResult(token, (char *)(text ?: @"").UTF8String, 1, (char *)error.UTF8String);
}
- (void)finish:(uint64_t)token {
    if (self.token != token) return;
    if (!self.task) {
        [self complete:nil error:@"尚未开始收音，请在授权后重新录音"];
        return;
    }
    [self endCapture];
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 8 * NSEC_PER_SEC), dispatch_get_main_queue(), ^{
        if (self.token == token) [self complete:nil error:@"语音识别未返回最终文本，请重试"];
    });
}
- (void)startCapture:(uint64_t)token {
    if (self.token != token) return;
    self.recognizer = CV_AUTORELEASE([[SFSpeechRecognizer alloc] initWithLocale:[NSLocale localeWithLocaleIdentifier:@"zh-CN"]]);
    if (!self.recognizer.available) { [self complete:nil error:@"中文语音识别暂不可用"]; return; }
    AVAudioSession *audio = AVAudioSession.sharedInstance;
    NSError *err = nil;
    if (![audio setCategory:AVAudioSessionCategoryRecord mode:AVAudioSessionModeMeasurement options:0 error:&err] ||
        ![audio setActive:YES error:&err]) { [self complete:nil error:err.localizedDescription ?: @"麦克风不可用"]; return; }
    self.audioActive = YES;
    self.engine = CV_AUTORELEASE([[AVAudioEngine alloc] init]);
    self.request = CV_AUTORELEASE([[SFSpeechAudioBufferRecognitionRequest alloc] init]);
    self.request.shouldReportPartialResults = YES;
    if (@available(iOS 13, *)) self.request.requiresOnDeviceRecognition = self.recognizer.supportsOnDeviceRecognition;
    self.request.contextualStrings = @[@"三比二", @"一千五百三十六", @"生成两张", @"在电脑上定位这张"];
    AVAudioInputNode *input = self.engine.inputNode;
    AVAudioFormat *format = [input outputFormatForBus:0];
    if (format.channelCount == 0 || format.sampleRate <= 0) { [self complete:nil error:@"未找到可用的麦克风"]; return; }
    SFSpeechAudioBufferRecognitionRequest *request = self.request;
    @try {
        [input installTapOnBus:0 bufferSize:1024 format:format block:^(AVAudioPCMBuffer *buffer, AVAudioTime *when) {
            [request appendAudioPCMBuffer:buffer];
        }];
        self.tapped = YES;
    } @catch (NSException *exception) {
        [self complete:nil error:@"无法开始录音，请检查音频输入"];
        return;
    }
    self.task = [self.recognizer recognitionTaskWithRequest:request resultHandler:^(SFSpeechRecognitionResult *result, NSError *error) {
        dispatch_async(dispatch_get_main_queue(), ^{
            if (self.token != token) return;
            NSString *text = result.bestTranscription.formattedString;
            if (result.isFinal) [self complete:text error:text.length ? nil : @"未识别到语音"];
            else if (error) [self complete:nil error:error.localizedDescription];
            else if (text.length) cvSpeechResult(token, (char *)text.UTF8String, 0, NULL);
        });
    }];
    [self.engine prepare];
    if (![self.engine startAndReturnError:&err]) [self complete:nil error:err.localizedDescription ?: @"录音启动失败"];
}
- (void)begin:(uint64_t)token {
    self.token = token;
    [SFSpeechRecognizer requestAuthorization:^(SFSpeechRecognizerAuthorizationStatus status) {
        dispatch_async(dispatch_get_main_queue(), ^{
            if (self.token != token) return;
            if (status != SFSpeechRecognizerAuthorizationStatusAuthorized) {
                [self complete:nil error:@"请在 iPhone 设置中允许语音识别"]; return;
            }
            void (^answer)(BOOL) = ^(BOOL allowed) {
                dispatch_async(dispatch_get_main_queue(), ^{
                    if (self.token != token) return;
                    if (allowed) [self startCapture:token];
                    else [self complete:nil error:@"请在 iPhone 设置中允许麦克风"];
                });
            };
            if (@available(iOS 17, *)) [AVAudioApplication requestRecordPermissionWithCompletionHandler:answer];
            else [AVAudioSession.sharedInstance requestRecordPermission:answer];
        });
    }];
}
@end

void cvSpeechBegin(uint64_t token) {
    dispatch_async(dispatch_get_main_queue(), ^{ [session() begin:token]; });
}
void cvSpeechFinish(uint64_t token) {
    dispatch_async(dispatch_get_main_queue(), ^{ [session() finish:token]; });
}
void cvSpeechCancel(uint64_t token) {
    dispatch_async(dispatch_get_main_queue(), ^{ if (session().token == token) [session() reset]; });
}
